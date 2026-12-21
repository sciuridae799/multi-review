package anonymize

import (
	crand "crypto/rand"
	"fmt"
	"math/big"
	mrand "math/rand"

	"github.com/sciuridae799/multi-review/internal/schema"
)

// Submission captures a validated worker review together with its real identity before anonymization.
type Submission struct {
	WorkerIndex int
	Model       string
	Perspective string
	Output      schema.WorkerOutput
}

// AnonymizedSubmission strips real model name, vendor, and worker perspective so the Chairman
// judges findings strictly on technical evidence.
type AnonymizedSubmission struct {
	Label  string              `json:"label"`
	Output schema.WorkerOutput `json:"output"`
}

// Result holds the shuffled anonymous submissions, the reversible audit map (kept out of Chairman's prompt),
// and the mapping from original worker index to assigned label.
type Result struct {
	Submissions  []AnonymizedSubmission
	AuditMapping map[string]string
	IndexToLabel map[int]string
}

// LabelForIndex returns "Reviewer A", "Reviewer B", "Reviewer C", ...
func LabelForIndex(i int) string {
	if i < 26 {
		return fmt.Sprintf("Reviewer %c", 'A'+i)
	}
	return fmt.Sprintf("Reviewer %d", i+1)
}

// Shuffle randomly permutes worker submissions and assigns anonymous labels.
// When seed is nil, crypto/rand is used; when seed is non-nil, deterministic math/rand is used.
func Shuffle(submissions []Submission, seed *int64) (Result, error) {
	n := len(submissions)
	perm := make([]Submission, n)
	copy(perm, submissions)

	if seed != nil {
		rng := mrand.New(mrand.NewSource(*seed))
		rng.Shuffle(n, func(i, j int) {
			perm[i], perm[j] = perm[j], perm[i]
		})
	} else {
		for i := n - 1; i > 0; i-- {
			jBig, err := crand.Int(crand.Reader, big.NewInt(int64(i+1)))
			if err != nil {
				return Result{}, fmt.Errorf("crypto shuffle failed: %w", err)
			}
			j := int(jBig.Int64())
			perm[i], perm[j] = perm[j], perm[i]
		}
	}

	anon := make([]AnonymizedSubmission, 0, n)
	audit := make(map[string]string, n)
	idxToLabel := make(map[int]string, n)

	for i, sub := range perm {
		label := LabelForIndex(i)
		// Deep-copy findings slice to prevent accidental shared mutation.
		copiedFindings := make([]schema.Finding, len(sub.Output.Findings))
		copy(copiedFindings, sub.Output.Findings)
		for k := range copiedFindings {
			copiedFindings[k].RaisedBy = []string{label}
		}

		anon = append(anon, AnonymizedSubmission{
			Label: label,
			Output: schema.WorkerOutput{
				Verdict:  sub.Output.Verdict,
				Summary:  sub.Output.Summary,
				Findings: copiedFindings,
			},
		})
		audit[label] = fmt.Sprintf("%s (%s)", sub.Model, sub.Perspective)
		idxToLabel[sub.WorkerIndex] = label
	}

	return Result{
		Submissions:  anon,
		AuditMapping: audit,
		IndexToLabel: idxToLabel,
	}, nil
}
