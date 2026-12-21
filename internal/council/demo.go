package council

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sciuridae799/multi-review/internal/anonymize"
	"github.com/sciuridae799/multi-review/internal/client"
	"github.com/sciuridae799/multi-review/internal/prompt"
	"github.com/sciuridae799/multi-review/internal/schema"
)

// DemoDiff returns a realistic Go payment withdrawal diff with concurrency, idempotency,
// rollback, boundary, and observability defects for offline --demo execution.
func DemoDiff() string {
	return `diff --git a/internal/ledger/withdraw.go b/internal/ledger/withdraw.go
index 2c8f411..9b7e3d2 100644
--- a/internal/ledger/withdraw.go
+++ b/internal/ledger/withdraw.go
@@ -1,18 +1,66 @@
 package ledger
 
 import (
+	"context"
 	"errors"
 	"sync"
+	"time"
 )
 
 type WithdrawRequest struct {
 	IdempotencyKey string
 	AccountID      string
-	AmountCents    int64
+	AmountCents    int64
+	FeeCents       int64
+}
+
+type TransferReceipt struct {
+	TxID string
+}
+
+type TransferResponse struct {
+	Status  string
+	Receipt *TransferReceipt
+}
+
+type Gateway interface {
+	Transfer(ctx context.Context, key, accountID string, cents int64) (*TransferResponse, error)
+}
+
+type AuditSink interface {
+	Emit(ctx context.Context, event string, accountID string, cents int64) error
 }
 
 type Service struct {
 	mu       sync.Mutex
 	balances map[string]int64
+	seen     map[string]*TransferReceipt
+	gateway  Gateway
+	audit    AuditSink
+}
+
+func (s *Service) Withdraw(ctx context.Context, req WithdrawRequest) (string, error) {
+	if receipt, ok := s.seen[req.IdempotencyKey]; ok {
+		return receipt.TxID, nil
+	}
+
+	total := req.AmountCents + req.FeeCents
+	if s.balances[req.AccountID] < total {
+		return "", errors.New("insufficient balance")
+	}
+
+	s.mu.Lock()
+	s.balances[req.AccountID] -= total
+	s.mu.Unlock()
+
+	callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
+	defer cancel()
+	resp, err := s.gateway.Transfer(callCtx, req.IdempotencyKey, req.AccountID, total)
+	if err != nil {
+		s.mu.Lock()
+		s.balances[req.AccountID] += total
+		s.mu.Unlock()
+		return "", err
+	}
+
+	s.seen[req.IdempotencyKey] = resp.Receipt
+	_ = s.audit.Emit(ctx, "withdraw.settled", req.AccountID, total)
+	return resp.Receipt.TxID, nil
 }
`
}

// DemoConfig builds a realistic 1-chairman, 3-worker configuration for --demo mode.
func DemoConfig(seed *int64, showAudit bool) Config {
	if seed == nil {
		defaultSeed := int64(42)
		seed = &defaultSeed
	}
	return Config{
		Workers: []client.ModelConfig{
			{Name: "deepseek-chat", Model: "deepseek-chat", Perspective: prompt.PerspectiveLogic},
			{Name: "doubao-1-5-pro-32k", Model: "doubao-1-5-pro-32k", Perspective: prompt.PerspectiveConcurrency},
			{Name: "qwen-plus", Model: "qwen-plus", Perspective: prompt.PerspectiveArch},
		},
		Chairman:  client.ModelConfig{Name: "claude-sonnet-4-6", Model: "claude-sonnet-4-6"},
		Seed:      seed,
		ShowAudit: showAudit,
	}
}

// DemoCompleter simulates heterogeneous Stage 1 workers and Chairman synthesis locally while exercising
// the full concurrent runner, anonymizer, schema validator, nit filter, and report renderer.
type DemoCompleter struct{}

func NewDemoCompleter() *DemoCompleter {
	return &DemoCompleter{}
}

func (d *DemoCompleter) Complete(ctx context.Context, model client.ModelConfig, systemPrompt, userPrompt string) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(15 * time.Millisecond):
	}

	// Stage 3 Chairman call: inspect the ACTUAL shuffled anonymous submissions embedded in userPrompt.
	if strings.Contains(systemPrompt, "Chairman adjudicating an anonymous multi-model code review council") {
		return synthesizeDemoChairman(userPrompt)
	}

	switch model.Perspective {
	case prompt.PerspectiveLogic:
		return marshalJSON(schema.WorkerOutput{
			Verdict: schema.VerdictBlock,
			Summary: "Withdrawal validation misses non-positive amount checks, overflow protection, and nil receipt handling.",
			Findings: []schema.Finding{
				{
					Severity:       schema.SeverityP1,
					File:           "internal/ledger/withdraw.go",
					LineStart:      47,
					LineEnd:        51,
					Confidence:     0.94,
					Title:          "Missing non-positive amount check and int64 overflow on AmountCents + FeeCents",
					Body:           "req.AmountCents and req.FeeCents are never validated to be > 0, and req.AmountCents + req.FeeCents can wrap around int64 max into a negative total. A negative total passes the balance comparison and credits the caller's balance on line 54.",
					Recommendation: "Reject AmountCents <= 0 or FeeCents < 0 up front and guard against int64 addition overflow before computing total.",
				},
				{
					Severity:       schema.SeverityP1,
					File:           "internal/ledger/withdraw.go",
					LineStart:      65,
					LineEnd:        68,
					Confidence:     0.91,
					Title:          "Unchecked nil resp or resp.Receipt dereference panics after settlement",
					Body:           "If gateway.Transfer returns a nil response or a TransferResponse with Receipt == nil on a non-error status, line 68 panics on resp.Receipt.TxID after funds were already transferred and line 66 caches a nil pointer.",
					Recommendation: "Validate resp != nil && resp.Receipt != nil && resp.Receipt.TxID != \"\" before caching and returning.",
				},
				{
					Severity:       schema.SeverityP2,
					File:           "internal/ledger/withdraw.go",
					LineStart:      67,
					LineEnd:        67,
					Confidence:     0.78,
					Title:          "Swallowed audit emission error on settled withdrawal",
					Body:           "Line 67 discards the error returned by s.audit.Emit. For non-blocking telemetry sinks this should not roll back settlement, so impact is moderate rather than blocking.",
					Recommendation: "Log the failure and increment a metric counter while returning the settled TxID.",
				},
			},
		})

	case prompt.PerspectiveConcurrency:
		return marshalJSON(schema.WorkerOutput{
			Verdict: schema.VerdictBlock,
			Summary: "Critical race conditions on shared maps and an unsafe rollback on ambiguous gateway timeout allow double-spend and silent fund loss.",
			Findings: []schema.Finding{
				{
					Severity:       schema.SeverityP0,
					File:           "internal/ledger/withdraw.go",
					LineStart:      42,
					LineEnd:        66,
					Confidence:     0.98,
					Title:          "Unsynchronized map access and TOCTOU check-then-act race allow double-spend and fatal map panic",
					Body:           "s.seen is read on line 43 and written on line 66 without holding s.mu, causing a fatal Go runtime panic under concurrent Withdraw calls. Additionally, s.balances[req.AccountID] is read without s.mu on line 48 and deducted later on line 54, allowing two concurrent requests with the same or different IdempotencyKey to pass balance and idempotency checks simultaneously and double-spend.",
					Recommendation: "Guard s.seen and s.balances atomically under s.mu using an in-flight idempotency state entry (pending/settled) checked and reserved before releasing the lock for the gateway call.",
				},
				{
					Severity:       schema.SeverityP0,
					File:           "internal/ledger/withdraw.go",
					LineStart:      58,
					LineEnd:        64,
					Confidence:     0.95,
					Title:          "Immediate balance refund on gateway timeout risks silent double-credit when upstream settles",
					Body:           "On any gateway.Transfer error—including callCtx timeout (context.DeadlineExceeded) or network drop after the upstream processed the transfer—lines 60-63 immediately refund total to s.balances. If the gateway actually settled the payout, the user retains full balance and receives the payout.",
					Recommendation: "Only auto-refund on definitive terminal rejections from the gateway. On timeout or transport errors, hold the funds in a pending/reconcile state and resolve asynchronously via idempotent status query.",
				},
			},
		})

	case prompt.PerspectiveArch:
		return marshalJSON(schema.WorkerOutput{
			Verdict: schema.VerdictNeedsRevision,
			Summary: "Unbounded in-memory idempotency map leaks memory and discarded audit errors create a ledger reconciliation blind spot.",
			Findings: []schema.Finding{
				{
					Severity:       schema.SeverityP1,
					File:           "internal/ledger/withdraw.go",
					LineStart:      67,
					LineEnd:        67,
					Confidence:     0.89,
					Title:          "Swallowed audit sink error creates compliance and ledger reconciliation blind spot",
					Body:           "Line 67 silently drops errors from s.audit.Emit after funds move. Without durable recording or alerting, failed audit writes leave settled payouts missing from compliance ledgers and reconciliation pipelines.",
					Recommendation: "Persist audit events via a transactional outbox or durable retry queue, and emit a high-priority error metric when enqueueing fails.",
				},
				{
					Severity:       schema.SeverityP2,
					File:           "internal/ledger/withdraw.go",
					LineStart:      37,
					LineEnd:        66,
					Confidence:     0.86,
					Title:          "Unbounded s.seen idempotency map grows without eviction",
					Body:           "Every settled withdrawal inserts a key into s.seen with no TTL, capacity bound, or durable store backing, causing unbounded heap growth and loss of idempotency protection across process restarts.",
					Recommendation: "Back idempotency keys with durable storage plus a bounded TTL cache.",
				},
				// Deliberately planted style nit to prove schema validator filters it out during --demo.
				{
					Severity:       schema.SeverityP2,
					File:           "internal/ledger/withdraw.go",
					LineStart:      42,
					LineEnd:        42,
					Confidence:     0.70,
					Title:          "Rename parameter req to withdrawReq for naming convention clarity",
					Body:           "Using a more descriptive variable name improves readability.",
					Recommendation: "Rename parameter req to withdrawReq.",
				},
			},
		})

	default:
		return "", fmt.Errorf("unexpected demo worker perspective: %s", model.Perspective)
	}
}

func synthesizeDemoChairman(userPrompt string) (string, error) {
	// Extract the exact anonymized submissions JSON from the Chairman prompt so Reviewer A/B/C attributions
	// strictly mirror whatever shuffle permutation Stage 2 produced.
	subs, err := extractAnonymizedSubmissions(userPrompt)
	if err != nil {
		return "", err
	}

	var logicLabel, concurrencyLabel, archLabel string
	for _, s := range subs {
		for _, f := range s.Output.Findings {
			switch {
			case strings.Contains(f.Title, "TOCTOU"):
				concurrencyLabel = s.Label
			case strings.Contains(f.Title, "overflow"):
				logicLabel = s.Label
			case strings.Contains(f.Title, "Unbounded s.seen"):
				archLabel = s.Label
			}
		}
	}

	report := schema.ReviewReport{
		Verdict: schema.VerdictBlock,
		Summary: "Blocking concurrency, idempotency, and ambiguous-timeout rollback defects in Withdraw expose the ledger to double-spend and runtime panics. Reviewers also surfaced input-overflow and nil-receipt hazards, and diverged on the severity of the swallowed audit error.",
		Findings: []schema.Finding{
			{
				Severity:       schema.SeverityP0,
				File:           "internal/ledger/withdraw.go",
				LineStart:      42,
				LineEnd:        66,
				Confidence:     0.98,
				Title:          "Unsynchronized map access and TOCTOU race enable double-spend and map panic",
				Body:           "s.seen is accessed concurrently without s.mu (lines 43, 66), triggering a fatal concurrent map read/write panic. Balance checking on line 48 also occurs outside s.mu before deduction on line 54, allowing concurrent requests to bypass both idempotency and balance checks.",
				Recommendation: "Protect idempotency reservation and balance debit in one atomic critical section under s.mu using a pending/settled state machine per IdempotencyKey.",
				RaisedBy:       nonEmpty(concurrencyLabel),
			},
			{
				Severity:       schema.SeverityP0,
				File:           "internal/ledger/withdraw.go",
				LineStart:      58,
				LineEnd:        64,
				Confidence:     0.95,
				Title:          "Blind balance refund on gateway timeout causes silent loss when upstream settles",
				Body:           "Any error from s.gateway.Transfer—including the 3s context timeout—triggers an immediate balance refund (lines 60-63). If the upstream gateway already executed the payout before timing out, the ledger credits the account back while funds leave externally.",
				Recommendation: "Refund automatically only on explicit terminal gateway rejections; keep funds locked in pending state on timeouts and reconcile via an idempotent status poll.",
				RaisedBy:       nonEmpty(concurrencyLabel),
			},
			{
				Severity:       schema.SeverityP1,
				File:           "internal/ledger/withdraw.go",
				LineStart:      47,
				LineEnd:        51,
				Confidence:     0.94,
				Title:          "Unchecked non-positive amounts and int64 overflow can credit balance instead of debiting",
				Body:           "req.AmountCents and req.FeeCents lack positivity checks and overflow protection before addition on line 47. A negative or overflowing total passes s.balances[req.AccountID] < total and increases the caller's balance on line 54.",
				Recommendation: "Enforce AmountCents > 0, FeeCents >= 0, and AmountCents <= math.MaxInt64 - FeeCents before any balance check.",
				RaisedBy:       nonEmpty(logicLabel),
			},
			{
				Severity:       schema.SeverityP1,
				File:           "internal/ledger/withdraw.go",
				LineStart:      65,
				LineEnd:        68,
				Confidence:     0.91,
				Title:          "Nil resp or resp.Receipt dereference panics after upstream transfer completes",
				Body:           "Line 68 dereferences resp.Receipt.TxID without verifying resp != nil && resp.Receipt != nil, crashing the handler and caching a nil receipt after an external payout succeeded.",
				Recommendation: "Check resp != nil && resp.Receipt != nil && resp.Receipt.TxID != \"\" and surface a reconciliation error rather than panicking.",
				RaisedBy:       nonEmpty(logicLabel),
			},
			{
				Severity:       schema.SeverityP1,
				File:           "internal/ledger/withdraw.go",
				LineStart:      67,
				LineEnd:        67,
				Confidence:     0.89,
				Title:          "Swallowed audit sink error breaks post-settlement compliance and reconciliation",
				Body:           "Line 67 discards errors from s.audit.Emit on a money-movement path. While audit failure should not reverse an already-settled transfer, silent dropping leaves no alert or retry trail for reconciliation.",
				Recommendation: "Record audit emission via a durable outbox or retry queue and increment an alertable error metric on failure without rolling back settlement.",
				RaisedBy:       nonEmpty(archLabel, logicLabel),
				Disagreement:   fmt.Sprintf("%s rated P1 (ledger compliance blind spot) while %s rated P2 (non-blocking telemetry). Ruled P1 with non-blocking outbox remediation.", archLabel, logicLabel),
			},
			{
				Severity:       schema.SeverityP2,
				File:           "internal/ledger/withdraw.go",
				LineStart:      37,
				LineEnd:        66,
				Confidence:     0.86,
				Title:          "Unbounded in-memory idempotency map leaks memory and resets on restart",
				Body:           "s.seen retains every IdempotencyKey indefinitely in process memory without eviction or persistence, leading to OOM risk and broken replay protection after restarts.",
				Recommendation: "Persist idempotency records in durable storage with a bounded TTL cache in memory.",
				RaisedBy:       nonEmpty(archLabel),
			},
		},
		Disagreements: []schema.DisagreementRecord{
			{
				Topic:     "Severity of swallowed s.audit.Emit error on settled withdrawal",
				File:      "internal/ledger/withdraw.go",
				LineStart: 67,
				Positions: map[string]string{
					archLabel:  "P1 — Money-movement audit loss breaks financial reconciliation and compliance guarantees; requires durable outbox or retry queue.",
					logicLabel: "P2 — Audit emission is auxiliary telemetry and should not fail an already-settled payout; structured logging and a metric counter are sufficient.",
				},
				ChairmanRuling: "Ruled P1. Both reviewers are partly right: audit failure must not roll back a settled transfer, yet silently discarding it on a ledger path is unacceptable. Use an asynchronous durable outbox with alerting.",
			},
		},
	}

	return marshalJSON(report)
}

func extractAnonymizedSubmissions(userPrompt string) ([]anonymize.AnonymizedSubmission, error) {
	marker := "```json\n"
	start := strings.Index(userPrompt, marker)
	if start == -1 {
		return nil, fmt.Errorf("demo chairman: anonymized JSON block not found")
	}
	rest := userPrompt[start+len(marker):]
	end := strings.Index(rest, "\n```")
	if end == -1 {
		return nil, fmt.Errorf("demo chairman: unterminated JSON block")
	}
	var subs []anonymize.AnonymizedSubmission
	if err := json.Unmarshal([]byte(rest[:end]), &subs); err != nil {
		return nil, fmt.Errorf("demo chairman: decode submissions: %w", err)
	}
	return subs, nil
}

func marshalJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func nonEmpty(items ...string) []string {
	out := make([]string, 0, len(items))
	for _, s := range items {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
