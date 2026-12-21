package council

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/sciuridae799/multi-review/internal/schema"
)

// RenderJSON serializes the ReviewReport into indented JSON.
func RenderJSON(report *schema.ReviewReport) (string, error) {
	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal report JSON: %w", err)
	}
	return string(b) + "\n", nil
}

// RenderMarkdown formats the adjudicated ReviewReport as a structured Markdown review sheet.
func RenderMarkdown(report *schema.ReviewReport, showAudit bool) string {
	var b strings.Builder

	fmt.Fprintf(&b, "# Multi-Review Report\n\n")
	fmt.Fprintf(&b, "- **Verdict**: `%s`\n", report.Verdict)

	p0, p1, p2 := countSeverities(report.Findings)
	fmt.Fprintf(&b, "- **Findings**: %d total (`P0`: %d, `P1`: %d, `P2`: %d)", len(report.Findings), p0, p1, p2)
	if report.DroppedCount > 0 {
		fmt.Fprintf(&b, " | **Filtered Nits/Invalid**: %d", report.DroppedCount)
	}
	b.WriteByte('\n')

	if report.Degraded {
		fmt.Fprintf(&b, "- **Status**: `DEGRADED` — %s\n", report.DegradedReason)
	} else {
		fmt.Fprintf(&b, "- **Status**: `FULL_QUORUM` (%d/%d workers succeeded)\n", len(report.WorkerStatuses), len(report.WorkerStatuses))
	}

	fmt.Fprintf(&b, "\n## Summary\n\n%s\n", report.Summary)

	fmt.Fprintf(&b, "\n## Findings\n")
	if len(report.Findings) == 0 {
		fmt.Fprintf(&b, "\nNo verified P0/P1/P2 defects found.\n")
	} else {
		groups := []struct {
			sev   schema.Severity
			label string
		}{
			{schema.SeverityP0, "P0 — Blocking"},
			{schema.SeverityP1, "P1 — High"},
			{schema.SeverityP2, "P2 — Medium"},
		}
		for _, g := range groups {
			var subset []schema.Finding
			for _, f := range report.Findings {
				if f.Severity == g.sev {
					subset = append(subset, f)
				}
			}
			if len(subset) == 0 {
				continue
			}
			fmt.Fprintf(&b, "\n### %s\n", g.label)
			for _, f := range subset {
				loc := formatLocation(f.File, f.LineStart, f.LineEnd)
				raisedBy := "Chairman"
				if len(f.RaisedBy) > 0 {
					raisedBy = strings.Join(f.RaisedBy, ", ")
				}
				fmt.Fprintf(&b, "\n#### [%s] %s\n\n", f.ID, f.Title)
				fmt.Fprintf(&b, "- **Location**: `%s` | **Confidence**: %.0f%% | **Raised By**: %s\n", loc, f.Confidence*100, raisedBy)
				fmt.Fprintf(&b, "- **Analysis**: %s\n", f.Body)
				fmt.Fprintf(&b, "- **Recommendation**: %s\n", f.Recommendation)
				if f.Disagreement != "" {
					fmt.Fprintf(&b, "- **Disagreement**: %s\n", f.Disagreement)
				}
			}
		}
	}

	if len(report.Disagreements) > 0 {
		fmt.Fprintf(&b, "\n## Reviewer Disagreements\n")
		for i, d := range report.Disagreements {
			loc := ""
			if d.File != "" {
				if d.LineStart > 0 {
					loc = fmt.Sprintf(" (`%s:%d`)", d.File, d.LineStart)
				} else {
					loc = fmt.Sprintf(" (`%s`)", d.File)
				}
			}
			fmt.Fprintf(&b, "\n### D%02d · %s%s\n\n", i+1, d.Topic, loc)

			labels := make([]string, 0, len(d.Positions))
			for k := range d.Positions {
				labels = append(labels, k)
			}
			sort.Strings(labels)
			for _, label := range labels {
				fmt.Fprintf(&b, "- **%s**: %s\n", label, d.Positions[label])
			}
			fmt.Fprintf(&b, "- **Chairman Ruling**: %s\n", d.ChairmanRuling)
		}
	}

	if len(report.WorkerStatuses) > 0 {
		fmt.Fprintf(&b, "\n## Execution Telemetry\n\n")
		fmt.Fprintf(&b, "| Reviewer | Perspective | Status | Latency | Valid Findings | Filtered |\n")
		fmt.Fprintf(&b, "| --- | --- | --- | ---: | ---: | ---: |\n")
		for _, ws := range report.WorkerStatuses {
			statusText := ws.Status
			if ws.Error != "" {
				statusText = fmt.Sprintf("%s (%s)", ws.Status, truncate(ws.Error, 48))
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %dms | %d | %d |\n",
				ws.Label, ws.Perspective, statusText, ws.LatencyMs, ws.FindingCount, ws.DroppedCount)
		}
	}

	if showAudit && len(report.AuditMapping) > 0 {
		fmt.Fprintf(&b, "\n### Audit Mapping\n\n")
		fmt.Fprintf(&b, "Hidden from Chairman during synthesis:\n\n")
		labels := make([]string, 0, len(report.AuditMapping))
		for k := range report.AuditMapping {
			labels = append(labels, k)
		}
		sort.Strings(labels)
		for _, label := range labels {
			fmt.Fprintf(&b, "- `%s` -> %s\n", label, report.AuditMapping[label])
		}
	}

	return b.String()
}

func countSeverities(findings []schema.Finding) (p0, p1, p2 int) {
	for _, f := range findings {
		switch f.Severity {
		case schema.SeverityP0:
			p0++
		case schema.SeverityP1:
			p1++
		case schema.SeverityP2:
			p2++
		}
	}
	return p0, p1, p2
}

func formatLocation(file string, start, end int) string {
	if end <= start {
		return fmt.Sprintf("%s:%d", file, start)
	}
	return fmt.Sprintf("%s:%d-%d", file, start, end)
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-3]) + "..."
}
