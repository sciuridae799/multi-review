package schema

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Verdict represents the gate decision for a code change.
type Verdict string

const (
	VerdictApprove       Verdict = "APPROVE"
	VerdictNeedsRevision Verdict = "NEEDS_REVISION"
	VerdictBlock         Verdict = "BLOCK"
)

// Severity represents the impact priority of a single finding.
type Severity string

const (
	SeverityP0 Severity = "P0"
	SeverityP1 Severity = "P1"
	SeverityP2 Severity = "P2"
)

// MinConfidence is the floor below which speculative findings are discarded.
const MinConfidence = 0.50

// Finding is a single grounded defect raised against a specific line range in the diff.
type Finding struct {
	ID             string   `json:"id,omitempty"`
	Severity       Severity `json:"severity"`
	File           string   `json:"file"`
	LineStart      int      `json:"line_start"`
	LineEnd        int      `json:"line_end"`
	Confidence     float64  `json:"confidence"`
	Title          string   `json:"title"`
	Body           string   `json:"body"`
	Recommendation string   `json:"recommendation"`
	RaisedBy       []string `json:"raised_by,omitempty"`
	Disagreement   string   `json:"disagreement,omitempty"`
}

// DisagreementRecord explicitly surfaces conflicting reviewer opinions instead of averaging them away.
type DisagreementRecord struct {
	Topic          string            `json:"topic"`
	File           string            `json:"file,omitempty"`
	LineStart      int               `json:"line_start,omitempty"`
	Positions      map[string]string `json:"positions"`
	ChairmanRuling string            `json:"chairman_ruling"`
}

// WorkerOutput is the strict JSON payload required from every Stage 1 worker model.
type WorkerOutput struct {
	Verdict  Verdict   `json:"verdict"`
	Summary  string    `json:"summary"`
	Findings []Finding `json:"findings"`
}

// WorkerStatus tracks execution telemetry and failure state for each Stage 1 worker.
type WorkerStatus struct {
	Label        string `json:"label"`
	Perspective  string `json:"perspective"`
	Model        string `json:"model,omitempty"`
	Status       string `json:"status"` // "ok", "timeout", "failed"
	Error        string `json:"error,omitempty"`
	LatencyMs    int64  `json:"latency_ms"`
	FindingCount int    `json:"finding_count"`
	DroppedCount int    `json:"dropped_count,omitempty"`
}

// ReviewReport is the final Chairman-adjudicated structured review output.
type ReviewReport struct {
	Verdict        Verdict              `json:"verdict"`
	Summary        string               `json:"summary"`
	Degraded       bool                 `json:"degraded"`
	DegradedReason string               `json:"degraded_reason,omitempty"`
	Findings       []Finding            `json:"findings"`
	Disagreements  []DisagreementRecord `json:"disagreements,omitempty"`
	WorkerStatuses []WorkerStatus       `json:"worker_statuses"`
	AuditMapping   map[string]string    `json:"audit_mapping,omitempty"`
	DroppedCount   int                  `json:"dropped_count,omitempty"`
}

// ValidVerdict checks whether v is one of the accepted gate verdicts.
func ValidVerdict(v Verdict) bool {
	switch v {
	case VerdictApprove, VerdictNeedsRevision, VerdictBlock:
		return true
	default:
		return false
	}
}

// ValidSeverity checks whether s is P0, P1, or P2.
func ValidSeverity(s Severity) bool {
	switch s {
	case SeverityP0, SeverityP1, SeverityP2:
		return true
	default:
		return false
	}
}

// SeverityRank maps severity to a sort rank where lower means more severe.
func SeverityRank(s Severity) int {
	switch s {
	case SeverityP0:
		return 0
	case SeverityP1:
		return 1
	case SeverityP2:
		return 2
	default:
		return 99
	}
}

// NormalizeFilePath strips common git diff prefixes (a/, b/, ./) and normalizes slashes.
func NormalizeFilePath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.TrimPrefix(p, "a/")
	p = strings.TrimPrefix(p, "b/")
	p = strings.TrimPrefix(p, "./")
	if p == "" {
		return ""
	}
	return filepath.ToSlash(filepath.Clean(p))
}

// ExtractJSON locates and extracts the outermost JSON object from an LLM text response,
// tolerating Markdown code fences or brief leading/trailing commentary.
func ExtractJSON(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("empty response payload")
	}

	// Prefer fenced ```json ... ``` blocks when present.
	if idx := strings.Index(trimmed, "```"); idx != -1 {
		rest := trimmed[idx+3:]
		if nl := strings.Index(rest, "\n"); nl != -1 {
			rest = rest[nl+1:]
		}
		if end := strings.Index(rest, "```"); end != -1 {
			candidate := strings.TrimSpace(rest[:end])
			if strings.HasPrefix(candidate, "{") && strings.HasSuffix(candidate, "}") {
				return candidate, nil
			}
		}
	}

	// Fallback: balanced brace scan for the first top-level JSON object.
	start := strings.IndexByte(trimmed, '{')
	if start == -1 {
		return "", errors.New("no JSON object found in response")
	}

	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(trimmed); i++ {
		c := trimmed[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return trimmed[start : i+1], nil
			}
		}
	}
	return "", errors.New("unterminated JSON object in response")
}

// styleNitKeywords identifies low-value stylistic or cosmetic comments that violate the high-bar gate.
var styleNitKeywords = []string{
	"formatting",
	"gofmt",
	"goimports",
	"whitespace",
	"indentation",
	"line length",
	"naming convention",
	"variable name",
	"rename variable",
	"rename parameter",
	"missing comment",
	"add comment",
	"missing docstring",
	"code style",
	"import order",
	"blank line",
	"stylistic",
	"nitpick",
	"代码风格",
	"命名风格",
	"变量命名",
	"参数命名",
	"格式问题",
	"缩进",
	"注释缺失",
	"补充注释",
	"空行",
	"可读性建议",
}

// substantiveRiskSignals overrides style filtering when a finding clearly touches a functional or security hazard.
var substantiveRiskSignals = []string{
	"race", "deadlock", "nil", "panic", "overflow", "underflow", "injection",
	"auth", "bypass", "leak", "idempoten", "rollback", "double", "corrupt",
	"timeout", "swallow", "silent", "contract", "breaking", "security",
	"竞态", "死锁", "空指针", "溢出", "注入", "越权", "幂等", "回滚", "泄漏", "双花", "数据不一致", "吞没", "契约",
}

// IsStyleNit returns true when a finding is a low-value cosmetic/style nitpick rather than a real defect.
func IsStyleNit(f Finding) bool {
	if f.Severity == SeverityP0 {
		return false
	}
	combined := strings.ToLower(f.Title + " " + f.Body + " " + f.Recommendation)
	for _, sig := range substantiveRiskSignals {
		if strings.Contains(combined, sig) {
			return false
		}
	}
	for _, kw := range styleNitKeywords {
		if strings.Contains(combined, kw) {
			return true
		}
	}
	return false
}

// ValidateFinding validates strict grounding, structural fields, and confidence thresholds.
func ValidateFinding(f *Finding, diffFiles map[string]bool) error {
	f.Severity = Severity(strings.ToUpper(strings.TrimSpace(string(f.Severity))))
	if !ValidSeverity(f.Severity) {
		return fmt.Errorf("invalid severity %q", f.Severity)
	}

	f.File = NormalizeFilePath(f.File)
	if f.File == "" || f.File == "." {
		return errors.New("missing file path")
	}
	if len(diffFiles) > 0 && !diffFiles[f.File] {
		return fmt.Errorf("file %q not present in diff", f.File)
	}

	if f.LineStart <= 0 {
		return fmt.Errorf("invalid line_start %d", f.LineStart)
	}
	if f.LineEnd < f.LineStart {
		return fmt.Errorf("line_end %d precedes line_start %d", f.LineEnd, f.LineStart)
	}
	if f.Confidence < MinConfidence || f.Confidence > 1.0 {
		return fmt.Errorf("confidence %.2f out of accepted range [%.2f, 1.00]", f.Confidence, MinConfidence)
	}

	f.Title = strings.TrimSpace(f.Title)
	f.Body = strings.TrimSpace(f.Body)
	f.Recommendation = strings.TrimSpace(f.Recommendation)
	f.Disagreement = strings.TrimSpace(f.Disagreement)
	if f.Title == "" || f.Body == "" || f.Recommendation == "" {
		return errors.New("title, body, and recommendation must all be non-empty")
	}

	if IsStyleNit(*f) {
		return errors.New("dropped low-value style nitpick")
	}
	return nil
}

// FilterAndSortFindings validates every finding, drops invalid or low-value items, and sorts by severity/confidence.
func FilterAndSortFindings(findings []Finding, diffFiles map[string]bool) ([]Finding, int) {
	kept := make([]Finding, 0, len(findings))
	dropped := 0
	for _, f := range findings {
		candidate := f
		if err := ValidateFinding(&candidate, diffFiles); err != nil {
			dropped++
			continue
		}
		kept = append(kept, candidate)
	}

	sort.SliceStable(kept, func(i, j int) bool {
		ri, rj := SeverityRank(kept[i].Severity), SeverityRank(kept[j].Severity)
		if ri != rj {
			return ri < rj
		}
		if kept[i].Confidence != kept[j].Confidence {
			return kept[i].Confidence > kept[j].Confidence
		}
		if kept[i].File != kept[j].File {
			return kept[i].File < kept[j].File
		}
		return kept[i].LineStart < kept[j].LineStart
	})

	for i := range kept {
		if kept[i].ID == "" {
			kept[i].ID = fmt.Sprintf("F%02d", i+1)
		}
	}
	return kept, dropped
}

// ReconcileVerdict ensures the final gate verdict cannot under-report severe surviving findings.
func ReconcileVerdict(v Verdict, findings []Finding) Verdict {
	hasP0 := false
	hasP1 := false
	for _, f := range findings {
		if f.Severity == SeverityP0 {
			hasP0 = true
		} else if f.Severity == SeverityP1 {
			hasP1 = true
		}
	}
	if hasP0 {
		return VerdictBlock
	}
	if hasP1 && v == VerdictApprove {
		return VerdictNeedsRevision
	}
	return v
}

// ParseAndValidateWorkerOutput parses raw worker output JSON and filters invalid or ungrounded findings.
func ParseAndValidateWorkerOutput(raw string, diffFiles map[string]bool) (WorkerOutput, int, error) {
	payload, err := ExtractJSON(raw)
	if err != nil {
		return WorkerOutput{}, 0, fmt.Errorf("extract worker JSON: %w", err)
	}

	var out WorkerOutput
	if err := json.Unmarshal([]byte(payload), &out); err != nil {
		return WorkerOutput{}, 0, fmt.Errorf("decode worker JSON: %w", err)
	}

	out.Verdict = Verdict(strings.ToUpper(strings.TrimSpace(string(out.Verdict))))
	if !ValidVerdict(out.Verdict) {
		return WorkerOutput{}, 0, fmt.Errorf("invalid worker verdict %q", out.Verdict)
	}
	out.Summary = strings.TrimSpace(out.Summary)
	if out.Summary == "" {
		return WorkerOutput{}, 0, errors.New("worker summary is empty")
	}

	filtered, dropped := FilterAndSortFindings(out.Findings, diffFiles)
	out.Findings = filtered
	out.Verdict = ReconcileVerdict(out.Verdict, out.Findings)
	return out, dropped, nil
}

// ParseAndValidateReport parses raw Chairman synthesis JSON and enforces schema grounding and verdict invariants.
func ParseAndValidateReport(raw string, diffFiles map[string]bool) (ReviewReport, int, error) {
	payload, err := ExtractJSON(raw)
	if err != nil {
		return ReviewReport{}, 0, fmt.Errorf("extract chairman JSON: %w", err)
	}

	var rep ReviewReport
	if err := json.Unmarshal([]byte(payload), &rep); err != nil {
		return ReviewReport{}, 0, fmt.Errorf("decode chairman JSON: %w", err)
	}

	rep.Verdict = Verdict(strings.ToUpper(strings.TrimSpace(string(rep.Verdict))))
	if !ValidVerdict(rep.Verdict) {
		return ReviewReport{}, 0, fmt.Errorf("invalid chairman verdict %q", rep.Verdict)
	}
	rep.Summary = strings.TrimSpace(rep.Summary)
	if rep.Summary == "" {
		return ReviewReport{}, 0, errors.New("chairman summary is empty")
	}

	filtered, dropped := FilterAndSortFindings(rep.Findings, diffFiles)
	rep.Findings = filtered
	rep.DroppedCount = dropped
	rep.Verdict = ReconcileVerdict(rep.Verdict, rep.Findings)

	// Normalize disagreement records, discarding empty placeholders.
	cleanDisagreements := make([]DisagreementRecord, 0, len(rep.Disagreements))
	for _, d := range rep.Disagreements {
		d.Topic = strings.TrimSpace(d.Topic)
		d.File = NormalizeFilePath(d.File)
		d.ChairmanRuling = strings.TrimSpace(d.ChairmanRuling)
		if d.Topic == "" || d.ChairmanRuling == "" || len(d.Positions) < 2 {
			continue
		}
		cleanDisagreements = append(cleanDisagreements, d)
	}
	rep.Disagreements = cleanDisagreements

	return rep, dropped, nil
}
