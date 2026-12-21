package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sciuridae799/multi-review/internal/schema"
)

func TestCLIDemoMarkdownAndJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"--demo"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0 on --demo, got %d; stderr: %s", code, stderr.String())
	}

	md := stdout.String()
	for _, want := range []string{
		"# Multi-Review Report",
		"- **Verdict**: `BLOCK`",
		"### P0 — Blocking",
		"### P1 — High",
		"### P2 — Medium",
		"## Reviewer Disagreements",
		"## Execution Telemetry",
		"### Audit Mapping",
		"Filtered Nits/Invalid",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("demo markdown missing %q:\n%s", want, md)
		}
	}

	// Verify JSON output to --out file and --fail-on-block exit code 2.
	outFile := filepath.Join(t.TempDir(), "report.json")
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"--demo", "--format", "json", "--out", outFile, "--fail-on-block"}, strings.NewReader(""), &stdout, &stderr)
	if code != 2 {
		t.Fatalf("expected exit 2 with --fail-on-block on demo BLOCK verdict, got %d; stderr: %s", code, stderr.String())
	}

	rawJSON, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read json output: %v", err)
	}
	var rep schema.ReviewReport
	if err := json.Unmarshal(rawJSON, &rep); err != nil {
		t.Fatalf("decode json report: %v", err)
	}
	if rep.Verdict != schema.VerdictBlock {
		t.Fatalf("expected BLOCK verdict in JSON, got %s", rep.Verdict)
	}
	if len(rep.Findings) < 5 {
		t.Fatalf("expected >= 5 verified findings in demo, got %d", len(rep.Findings))
	}
	if len(rep.Disagreements) != 1 {
		t.Fatalf("expected 1 disagreement in demo, got %d", len(rep.Disagreements))
	}
	if rep.DroppedCount != 1 {
		t.Fatalf("expected 1 filtered style nit in demo, got %d", rep.DroppedCount)
	}
}
