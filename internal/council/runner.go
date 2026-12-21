package council

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sciuridae799/multi-review/internal/anonymize"
	"github.com/sciuridae799/multi-review/internal/client"
	"github.com/sciuridae799/multi-review/internal/diff"
	"github.com/sciuridae799/multi-review/internal/prompt"
	"github.com/sciuridae799/multi-review/internal/schema"
)

// Runner orchestrates parallel Stage 1 worker execution, Stage 2 anonymization, and Stage 3 Chairman synthesis.
type Runner struct {
	Config    Config
	Completer client.Completer
}

// NewRunner constructs a Runner with the given config and model client.
func NewRunner(cfg Config, completer client.Completer) (*Runner, error) {
	if err := cfg.ValidateAndNormalize(); err != nil {
		return nil, err
	}
	if completer == nil {
		completer = client.NewOpenAIClient()
	}
	return &Runner{
		Config:    cfg,
		Completer: completer,
	}, nil
}

type workerOutcome struct {
	index        int
	model        client.ModelConfig
	output       schema.WorkerOutput
	droppedCount int
	latencyMs    int64
	status       string
	err          error
}

// Run executes the complete 3-stage multi-model review pipeline on diffText.
func (r *Runner) Run(ctx context.Context, diffText string) (*schema.ReviewReport, error) {
	if strings.TrimSpace(diffText) == "" {
		return nil, errors.New("diff is empty")
	}

	diffFiles := diff.ExtractDiffFiles(diffText)
	annotatedDiff := diff.AnnotateLineNumbers(diffText)
	workerUserPrompt := prompt.BuildWorkerUserPrompt(annotatedDiff)

	// Stage 1: Parallel isolated worker execution.
	outcomes := make([]workerOutcome, len(r.Config.Workers))
	var wg sync.WaitGroup
	for i, w := range r.Config.Workers {
		wg.Add(1)
		go func(idx int, workerCfg client.ModelConfig) {
			defer wg.Done()
			start := time.Now()
			sysPrompt := prompt.WorkerSystemPrompt(workerCfg.Perspective)
			raw, err := r.Completer.Complete(ctx, workerCfg, sysPrompt, workerUserPrompt)
			elapsed := time.Since(start).Milliseconds()

			out := workerOutcome{
				index:     idx,
				model:     workerCfg,
				latencyMs: elapsed,
			}
			if err != nil {
				out.err = err
				if errors.Is(err, context.DeadlineExceeded) {
					out.status = "timeout"
				} else {
					out.status = "failed"
				}
				outcomes[idx] = out
				return
			}

			parsed, dropped, parseErr := schema.ParseAndValidateWorkerOutput(raw, diffFiles)
			if parseErr != nil {
				out.err = parseErr
				out.status = "failed"
				outcomes[idx] = out
				return
			}

			out.output = parsed
			out.droppedCount = dropped
			out.status = "ok"
			outcomes[idx] = out
		}(i, w)
	}
	wg.Wait()

	// Partition surviving and failed workers to support graceful partial degradation.
	submissions := make([]anonymize.Submission, 0, len(outcomes))
	failureNotes := make([]string, 0)
	workerDroppedTotal := 0

	for _, o := range outcomes {
		if o.status == "ok" {
			submissions = append(submissions, anonymize.Submission{
				WorkerIndex: o.index,
				Model:       o.model.DisplayName(),
				Perspective: o.model.Perspective,
				Output:      o.output,
			})
			workerDroppedTotal += o.droppedCount
		} else {
			failureNotes = append(failureNotes, fmt.Sprintf("%s [%s]: %v", o.model.DisplayName(), o.status, o.err))
		}
	}

	if len(submissions) == 0 {
		return nil, fmt.Errorf("all %d worker(s) failed: %s", len(outcomes), strings.Join(failureNotes, "; "))
	}

	// Stage 2: Randomize order and assign anonymous Reviewer A/B/C labels.
	anonResult, err := anonymize.Shuffle(submissions, r.Config.Seed)
	if err != nil {
		return nil, fmt.Errorf("anonymize worker outputs: %w", err)
	}

	// Stage 3: Chairman synthesis using ONLY anonymized submissions (zero vendor/model leakage).
	chairmanUserPrompt, err := prompt.BuildChairmanUserPrompt(annotatedDiff, anonResult.Submissions)
	if err != nil {
		return nil, err
	}

	chairmanRaw, err := r.Completer.Complete(ctx, r.Config.Chairman, prompt.ChairmanSystemPrompt(), chairmanUserPrompt)
	if err != nil {
		return nil, fmt.Errorf("chairman synthesis failed: %w", err)
	}

	report, chairmanDropped, err := schema.ParseAndValidateReport(chairmanRaw, diffFiles)
	if err != nil {
		return nil, fmt.Errorf("validate chairman output: %w", err)
	}

	// Attach execution telemetry and optional reversible audit mapping.
	statuses := make([]schema.WorkerStatus, 0, len(outcomes))
	for _, o := range outcomes {
		label := anonResult.IndexToLabel[o.index]
		if label == "" {
			label = "Unavailable"
		}
		st := schema.WorkerStatus{
			Label:        label,
			Perspective:  o.model.Perspective,
			Status:       o.status,
			LatencyMs:    o.latencyMs,
			FindingCount: len(o.output.Findings),
			DroppedCount: o.droppedCount,
		}
		if o.err != nil {
			st.Error = o.err.Error()
		}
		if r.Config.ShowAudit {
			st.Model = o.model.DisplayName()
		}
		statuses = append(statuses, st)
	}

	report.WorkerStatuses = statuses
	report.DroppedCount = workerDroppedTotal + chairmanDropped
	if r.Config.ShowAudit {
		report.AuditMapping = anonResult.AuditMapping
	}
	if len(failureNotes) > 0 {
		report.Degraded = true
		report.DegradedReason = fmt.Sprintf("%d/%d worker(s) unavailable (%s)",
			len(failureNotes), len(outcomes), strings.Join(failureNotes, "; "))
	}

	return &report, nil
}
