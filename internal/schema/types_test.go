package schema

import (
	"testing"
)

func TestExtractJSON(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{
			name: "plain json",
			raw:  `{"verdict":"APPROVE","summary":"clean","findings":[]}`,
		},
		{
			name: "fenced markdown json",
			raw:  "Here is the review:\n```json\n{\"verdict\":\"APPROVE\",\"summary\":\"clean\",\"findings\":[]}\n```\nDone.",
		},
		{
			name: "surrounding prose with braces inside string",
			raw:  `Analysis: {"verdict":"APPROVE","summary":"handles map{} safely","findings":[]} end`,
		},
		{
			name:    "no json at all",
			raw:     "Looks good to me!",
			wantErr: true,
		},
		{
			name:    "unterminated json",
			raw:     `{"verdict":"APPROVE"`,
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExtractJSON(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got payload %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got == "" {
				t.Fatalf("expected non-empty JSON")
			}
		})
	}
}

func TestParseAndValidateWorkerOutputFiltersUngroundedAndStyleNits(t *testing.T) {
	diffFiles := map[string]bool{
		"internal/ledger/withdraw.go": true,
	}

	raw := `{
	  "verdict": "APPROVE",
	  "summary": "Mixed valid, ungrounded, low-confidence, and stylistic findings.",
	  "findings": [
	    {
	      "severity": "P0",
	      "file": "b/internal/ledger/withdraw.go",
	      "line_start": 42,
	      "line_end": 50,
	      "confidence": 0.95,
	      "title": "Concurrent map write panic on s.seen",
	      "body": "s.seen is written without holding s.mu.",
	      "recommendation": "Protect s.seen with s.mu."
	    },
	    {
	      "severity": "P1",
	      "file": "internal/nonexistent/ghost.go",
	      "line_start": 10,
	      "line_end": 12,
	      "confidence": 0.90,
	      "title": "Hallucinated file defect",
	      "body": "File does not exist in diff.",
	      "recommendation": "Fix ghost file."
	    },
	    {
	      "severity": "P2",
	      "file": "internal/ledger/withdraw.go",
	      "line_start": 15,
	      "line_end": 15,
	      "confidence": 0.80,
	      "title": "Rename variable req for naming convention",
	      "body": "Variable name is too short.",
	      "recommendation": "Rename parameter req to withdrawReq."
	    },
	    {
	      "severity": "P2",
	      "file": "internal/ledger/withdraw.go",
	      "line_start": 20,
	      "line_end": 18,
	      "confidence": 0.85,
	      "title": "Invalid reversed line range",
	      "body": "LineEnd precedes LineStart.",
	      "recommendation": "Fix line range."
	    },
	    {
	      "severity": "P2",
	      "file": "internal/ledger/withdraw.go",
	      "line_start": 30,
	      "line_end": 32,
	      "confidence": 0.30,
	      "title": "Speculative low-confidence guess",
	      "body": "Might be slow maybe.",
	      "recommendation": "Monitor it."
	    }
	  ]
	}`

	out, dropped, err := ParseAndValidateWorkerOutput(raw, diffFiles)
	if err != nil {
		t.Fatalf("ParseAndValidateWorkerOutput failed: %v", err)
	}
	if dropped != 4 {
		t.Fatalf("expected 4 dropped findings (ungrounded + nit + invalid range + low confidence), got %d", dropped)
	}
	if len(out.Findings) != 1 {
		t.Fatalf("expected 1 surviving finding, got %d", len(out.Findings))
	}
	if out.Findings[0].File != "internal/ledger/withdraw.go" {
		t.Fatalf("expected normalized file path, got %q", out.Findings[0].File)
	}
	// Surviving P0 finding must escalate verdict from APPROVE -> BLOCK.
	if out.Verdict != VerdictBlock {
		t.Fatalf("expected verdict escalation to BLOCK on P0 finding, got %q", out.Verdict)
	}
}

func TestParseAndValidateReportSortingAndDisagreements(t *testing.T) {
	diffFiles := map[string]bool{"pkg/auth/token.go": true}
	raw := `{
	  "verdict": "APPROVE",
	  "summary": "Adjudicated findings.",
	  "findings": [
	    {
	      "severity": "P2",
	      "file": "pkg/auth/token.go",
	      "line_start": 80,
	      "line_end": 85,
	      "confidence": 0.75,
	      "title": "Unbounded session cache",
	      "body": "Cache has no eviction cap.",
	      "recommendation": "Bound cache size."
	    },
	    {
	      "severity": "P1",
	      "file": "pkg/auth/token.go",
	      "line_start": 25,
	      "line_end": 30,
	      "confidence": 0.90,
	      "title": "Missing clock skew validation",
	      "body": "Expired tokens remain accepted without nbf/exp check.",
	      "recommendation": "Enforce strict exp validation.",
	      "raised_by": ["Reviewer A", "Reviewer B"]
	    }
	  ],
	  "disagreements": [
	    {
	      "topic": "Token skew tolerance",
	      "file": "pkg/auth/token.go",
	      "line_start": 25,
	      "positions": {
	        "Reviewer A": "P1 blocking auth hygiene defect",
	        "Reviewer C": "P2 minor edge case"
	      },
	      "chairman_ruling": "Ruled P1 because expired tokens bypass revocation windows."
	    },
	    {
	      "topic": "Malformed single-party entry",
	      "positions": {"Reviewer A": "Only one side"},
	      "chairman_ruling": "Should be ignored"
	    }
	  ]
	}`

	rep, dropped, err := ParseAndValidateReport(raw, diffFiles)
	if err != nil {
		t.Fatalf("ParseAndValidateReport failed: %v", err)
	}
	if dropped != 0 {
		t.Fatalf("expected 0 dropped findings, got %d", dropped)
	}
	if len(rep.Findings) != 2 {
		t.Fatalf("expected 2 findings, got %d", len(rep.Findings))
	}
	if rep.Findings[0].Severity != SeverityP1 || rep.Findings[1].Severity != SeverityP2 {
		t.Fatalf("expected findings sorted P1 then P2, got %s then %s", rep.Findings[0].Severity, rep.Findings[1].Severity)
	}
	// P1 surviving finding must escalate APPROVE -> NEEDS_REVISION.
	if rep.Verdict != VerdictNeedsRevision {
		t.Fatalf("expected verdict escalation to NEEDS_REVISION, got %q", rep.Verdict)
	}
	// Malformed disagreement with <2 positions must be dropped.
	if len(rep.Disagreements) != 1 {
		t.Fatalf("expected 1 valid disagreement, got %d", len(rep.Disagreements))
	}
}

func TestParseAndValidateWorkerOutputRejectsMalformedJSON(t *testing.T) {
	if _, _, err := ParseAndValidateWorkerOutput("not valid json at all", nil); err == nil {
		t.Fatalf("expected error on non-JSON output")
	}
	if _, _, err := ParseAndValidateWorkerOutput(`{"verdict":"UNKNOWN","summary":"x","findings":[]}`, nil); err == nil {
		t.Fatalf("expected error on unknown verdict")
	}
}
