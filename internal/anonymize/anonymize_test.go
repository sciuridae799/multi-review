package anonymize

import (
	"testing"

	"github.com/sciuridae799/multi-review/internal/schema"
)

func sampleSubmissions() []Submission {
	return []Submission{
		{
			WorkerIndex: 0,
			Model:       "deepseek-chat",
			Perspective: "逻辑与边界",
			Output: schema.WorkerOutput{
				Verdict: schema.VerdictNeedsRevision,
				Summary: "logic summary",
				Findings: []schema.Finding{
					{
						Severity:       schema.SeverityP1,
						File:           "a.go",
						LineStart:      10,
						LineEnd:        12,
						Confidence:     0.9,
						Title:          "nil deref",
						Body:           "pointer may be nil",
						Recommendation: "check nil",
					},
				},
			},
		},
		{
			WorkerIndex: 1,
			Model:       "doubao-pro",
			Perspective: "并发与安全",
			Output: schema.WorkerOutput{
				Verdict: schema.VerdictBlock,
				Summary: "concurrency summary",
				Findings: []schema.Finding{
					{
						Severity:       schema.SeverityP0,
						File:           "a.go",
						LineStart:      20,
						LineEnd:        25,
						Confidence:     0.95,
						Title:          "data race",
						Body:           "unsynchronized map write",
						Recommendation: "guard with mutex",
					},
				},
			},
		},
		{
			WorkerIndex: 2,
			Model:       "qwen-plus",
			Perspective: "契约与架构",
			Output: schema.WorkerOutput{
				Verdict: schema.VerdictNeedsRevision,
				Summary: "arch summary",
				Findings: []schema.Finding{
					{
						Severity:       schema.SeverityP2,
						File:           "a.go",
						LineStart:      30,
						LineEnd:        35,
						Confidence:     0.8,
						Title:          "unbounded cache",
						Body:           "map grows forever",
						Recommendation: "add eviction",
					},
				},
			},
		},
	}
}

func TestShuffleDeterministicAndReversible(t *testing.T) {
	subs := sampleSubmissions()
	seed := int64(42)

	res1, err := Shuffle(subs, &seed)
	if err != nil {
		t.Fatalf("Shuffle returned unexpected error: %v", err)
	}
	res2, err := Shuffle(subs, &seed)
	if err != nil {
		t.Fatalf("second Shuffle returned unexpected error: %v", err)
	}

	if len(res1.Submissions) != 3 {
		t.Fatalf("expected 3 anonymized submissions, got %d", len(res1.Submissions))
	}

	// Deterministic seed must produce identical assignment across runs.
	for i := range res1.Submissions {
		if res1.Submissions[i].Label != res2.Submissions[i].Label {
			t.Fatalf("label mismatch at %d: %q vs %q", i, res1.Submissions[i].Label, res2.Submissions[i].Label)
		}
		if res1.Submissions[i].Output.Summary != res2.Submissions[i].Output.Summary {
			t.Fatalf("order mismatch at %d: %q vs %q", i, res1.Submissions[i].Output.Summary, res2.Submissions[i].Output.Summary)
		}
		wantLabel := LabelForIndex(i)
		if res1.Submissions[i].Label != wantLabel {
			t.Fatalf("expected sequential label %q, got %q", wantLabel, res1.Submissions[i].Label)
		}
		// Every finding's RaisedBy must carry ONLY the anonymized label.
		for _, f := range res1.Submissions[i].Output.Findings {
			if len(f.RaisedBy) != 1 || f.RaisedBy[0] != wantLabel {
				t.Fatalf("expected RaisedBy [%q], got %v", wantLabel, f.RaisedBy)
			}
		}
	}

	// Reversible audit map must map every Reviewer label back to a unique real worker.
	if len(res1.AuditMapping) != 3 {
		t.Fatalf("expected 3 audit entries, got %d", len(res1.AuditMapping))
	}
	seenReal := make(map[string]bool)
	for label, realIdentity := range res1.AuditMapping {
		if label == "" || realIdentity == "" {
			t.Fatalf("empty audit entry: %q -> %q", label, realIdentity)
		}
		if seenReal[realIdentity] {
			t.Fatalf("duplicate real worker in audit mapping: %q", realIdentity)
		}
		seenReal[realIdentity] = true
	}

	// IndexToLabel must invert every worker index cleanly.
	for idx := 0; idx < 3; idx++ {
		lbl := res1.IndexToLabel[idx]
		if lbl == "" {
			t.Fatalf("missing IndexToLabel for worker %d", idx)
		}
		if _, ok := res1.AuditMapping[lbl]; !ok {
			t.Fatalf("IndexToLabel %q missing from AuditMapping", lbl)
		}
	}
}

func TestShuffleCryptoRandom(t *testing.T) {
	subs := sampleSubmissions()
	res, err := Shuffle(subs, nil)
	if err != nil {
		t.Fatalf("crypto Shuffle failed: %v", err)
	}
	if len(res.Submissions) != 3 || len(res.AuditMapping) != 3 {
		t.Fatalf("unexpected result lengths: subs=%d audit=%d", len(res.Submissions), len(res.AuditMapping))
	}
}
