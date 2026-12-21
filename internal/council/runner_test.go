package council

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sciuridae799/multi-review/internal/client"
	"github.com/sciuridae799/multi-review/internal/prompt"
	"github.com/sciuridae799/multi-review/internal/schema"
)

type mockChatReq struct {
	Model    string `json:"model"`
	Messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	} `json:"messages"`
}

func writeChatResponse(w http.ResponseWriter, content string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"choices": []map[string]any{
			{
				"message": map[string]string{
					"role":    "assistant",
					"content": content,
				},
			},
		},
	})
}

func TestRunnerParallelFanOutAnonymizationAndDisagreement(t *testing.T) {
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	var mu sync.Mutex
	var capturedChairmanPrompt string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req mockChatReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		if req.Model != "chairman-frontier" {
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(100 * time.Millisecond)
			inFlight.Add(-1)
		}

		switch req.Model {
		case "deepseek-chat":
			writeChatResponse(w, `{
			  "verdict": "NEEDS_REVISION",
			  "summary": "Found boundary bug and minor audit issue.",
			  "findings": [
			    {
			      "severity": "P1",
			      "file": "internal/ledger/withdraw.go",
			      "line_start": 47,
			      "line_end": 50,
			      "confidence": 0.92,
			      "title": "Negative amount bypasses balance check",
			      "body": "AmountCents is not validated > 0.",
			      "recommendation": "Reject AmountCents <= 0."
			    },
			    {
			      "severity": "P2",
			      "file": "internal/ledger/withdraw.go",
			      "line_start": 67,
			      "line_end": 67,
			      "confidence": 0.80,
			      "title": "Audit error ignored",
			      "body": "Telemetry error ignored.",
			      "recommendation": "Log warning."
			    }
			  ]
			}`)
		case "doubao-pro":
			writeChatResponse(w, `{
			  "verdict": "BLOCK",
			  "summary": "Found map race.",
			  "findings": [
			    {
			      "severity": "P0",
			      "file": "internal/ledger/withdraw.go",
			      "line_start": 42,
			      "line_end": 66,
			      "confidence": 0.97,
			      "title": "Concurrent map read/write race on s.seen",
			      "body": "s.seen accessed without mutex causes fatal runtime panic.",
			      "recommendation": "Guard s.seen under s.mu."
			    }
			  ]
			}`)
		case "qwen-plus":
			writeChatResponse(w, `{
			  "verdict": "NEEDS_REVISION",
			  "summary": "Audit failure breaks compliance.",
			  "findings": [
			    {
			      "severity": "P1",
			      "file": "internal/ledger/withdraw.go",
			      "line_start": 67,
			      "line_end": 67,
			      "confidence": 0.88,
			      "title": "Swallowed audit sink error",
			      "body": "Ledger settlement audit cannot be silently dropped.",
			      "recommendation": "Write to durable outbox."
			    },
			    {
			      "severity": "P2",
			      "file": "internal/ledger/withdraw.go",
			      "line_start": 42,
			      "line_end": 42,
			      "confidence": 0.75,
			      "title": "Rename variable req for code style",
			      "body": "Variable naming style suggestion.",
			      "recommendation": "Rename parameter req."
			    }
			  ]
			}`)
		case "chairman-frontier":
			mu.Lock()
			capturedChairmanPrompt = req.Messages[1].Content
			mu.Unlock()

			writeChatResponse(w, `{
			  "verdict": "BLOCK",
			  "summary": "Blocking map race confirmed; disagreement on audit severity adjudicated.",
			  "findings": [
			    {
			      "severity": "P0",
			      "file": "internal/ledger/withdraw.go",
			      "line_start": 42,
			      "line_end": 66,
			      "confidence": 0.97,
			      "title": "Concurrent map read/write race on s.seen",
			      "body": "s.seen is mutated without holding s.mu.",
			      "recommendation": "Lock s.mu around s.seen access.",
			      "raised_by": ["Reviewer A"]
			    },
			    {
			      "severity": "P1",
			      "file": "internal/ledger/withdraw.go",
			      "line_start": 67,
			      "line_end": 67,
			      "confidence": 0.88,
			      "title": "Swallowed audit sink error",
			      "body": "Audit write failure is discarded without alerting or retry.",
			      "recommendation": "Persist via async outbox and emit metric.",
			      "raised_by": ["Reviewer B", "Reviewer C"],
			      "disagreement": "Reviewer B rated P1 while Reviewer C rated P2."
			    }
			  ],
			  "disagreements": [
			    {
			      "topic": "Severity of swallowed audit error",
			      "file": "internal/ledger/withdraw.go",
			      "line_start": 67,
			      "positions": {
			        "Reviewer B": "P1 compliance and reconciliation risk",
			        "Reviewer C": "P2 auxiliary telemetry warning"
			      },
			      "chairman_ruling": "Ruled P1 with non-blocking durable outbox."
			    }
			  ]
			}`)
		default:
			http.Error(w, "unknown model", http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	seed := int64(99)
	cfg := Config{
		Workers: []client.ModelConfig{
			{Name: "deepseek-chat", Model: "deepseek-chat", BaseURL: srv.URL, APIKey: "test-key", Perspective: prompt.PerspectiveLogic, TimeoutSec: 5},
			{Name: "doubao-pro", Model: "doubao-pro", BaseURL: srv.URL, APIKey: "test-key", Perspective: prompt.PerspectiveConcurrency, TimeoutSec: 5},
			{Name: "qwen-plus", Model: "qwen-plus", BaseURL: srv.URL, APIKey: "test-key", Perspective: prompt.PerspectiveArch, TimeoutSec: 5},
		},
		Chairman:  client.ModelConfig{Name: "chairman-frontier", Model: "chairman-frontier", BaseURL: srv.URL, APIKey: "test-key", TimeoutSec: 5},
		Seed:      &seed,
		ShowAudit: true,
	}

	httpCli := client.NewOpenAIClient()
	httpCli.BaseBackoff = 10 * time.Millisecond
	runner, err := NewRunner(cfg, httpCli)
	if err != nil {
		t.Fatalf("NewRunner failed: %v", err)
	}

	report, err := runner.Run(context.Background(), DemoDiff())
	if err != nil {
		t.Fatalf("Runner.Run failed: %v", err)
	}

	// Verify genuine parallel fan-out across all 3 workers.
	if peak := maxInFlight.Load(); peak < 2 {
		t.Fatalf("expected parallel fan-out peak >= 2, got %d", peak)
	}

	// Verify Chairman prompt contains ONLY anonymized labels and leaks ZERO real model names or perspectives.
	mu.Lock()
	cPrompt := capturedChairmanPrompt
	mu.Unlock()
	for _, mustContain := range []string{"Reviewer A", "Reviewer B", "Reviewer C"} {
		if !strings.Contains(cPrompt, mustContain) {
			t.Fatalf("chairman prompt missing anonymous label %q", mustContain)
		}
	}
	for _, mustHide := range []string{"deepseek-chat", "doubao-pro", "qwen-plus", prompt.PerspectiveLogic, prompt.PerspectiveConcurrency, prompt.PerspectiveArch} {
		if strings.Contains(cPrompt, mustHide) {
			t.Fatalf("anonymization leak: chairman prompt exposed %q", mustHide)
		}
	}

	// Verify report structure, dropped style nit, disagreements, and audit mapping.
	if report.Degraded {
		t.Fatalf("expected non-degraded report, got degraded: %s", report.DegradedReason)
	}
	if report.Verdict != schema.VerdictBlock {
		t.Fatalf("expected verdict BLOCK, got %s", report.Verdict)
	}
	if report.DroppedCount != 1 {
		t.Fatalf("expected 1 dropped style nitpick from qwen-plus, got %d", report.DroppedCount)
	}
	if len(report.Disagreements) != 1 {
		t.Fatalf("expected 1 disagreement record, got %d", len(report.Disagreements))
	}
	if len(report.AuditMapping) != 3 {
		t.Fatalf("expected 3 audit mapping entries, got %d", len(report.AuditMapping))
	}

	md := RenderMarkdown(report, true)
	for _, want := range []string{"# Multi-Review Report", "BLOCK", "## Reviewer Disagreements", "### Audit Mapping"} {
		if !strings.Contains(md, want) {
			t.Fatalf("rendered markdown missing %q", want)
		}
	}
}

func TestRunnerPartialWorkerTimeoutDegradationAndRetry(t *testing.T) {
	var w1Attempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req mockChatReq
		_ = json.NewDecoder(r.Body).Decode(&req)

		switch req.Model {
		case "worker-retry":
			// First call returns HTTP 429; retry must succeed cleanly.
			if w1Attempts.Add(1) == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"message":"rate limited"}}`))
				return
			}
			writeChatResponse(w, `{"verdict":"NEEDS_REVISION","summary":"ok after retry","findings":[{"severity":"P1","file":"internal/ledger/withdraw.go","line_start":47,"line_end":50,"confidence":0.9,"title":"Missing amount check","body":"Negative amount allowed.","recommendation":"Check > 0."}]}`)
		case "worker-slow":
			// Simulate hanging upstream exceeding worker's 1s timeout.
			select {
			case <-r.Context().Done():
				return
			case <-time.After(3 * time.Second):
				writeChatResponse(w, `{"verdict":"APPROVE","summary":"late","findings":[]}`)
			}
		case "worker-malformed":
			// Return non-JSON garbage so worker fails schema parsing gracefully.
			writeChatResponse(w, `Sorry, I cannot output JSON right now.`)
		case "chairman-model":
			writeChatResponse(w, `{"verdict":"NEEDS_REVISION","summary":"Synthesized from surviving reviewer.","findings":[{"severity":"P1","file":"internal/ledger/withdraw.go","line_start":47,"line_end":50,"confidence":0.9,"title":"Missing amount check","body":"Negative amount allowed.","recommendation":"Check > 0.","raised_by":["Reviewer A"]}]}`)
		}
	}))
	defer srv.Close()

	cfg := Config{
		Workers: []client.ModelConfig{
			{Name: "w1", Model: "worker-retry", BaseURL: srv.URL, Perspective: prompt.PerspectiveLogic, TimeoutSec: 5},
			{Name: "w2", Model: "worker-slow", BaseURL: srv.URL, Perspective: prompt.PerspectiveConcurrency, TimeoutSec: 1},
			{Name: "w3", Model: "worker-malformed", BaseURL: srv.URL, Perspective: prompt.PerspectiveArch, TimeoutSec: 5},
		},
		Chairman:  client.ModelConfig{Name: "chairman", Model: "chairman-model", BaseURL: srv.URL, TimeoutSec: 5},
		ShowAudit: true,
	}

	httpCli := client.NewOpenAIClient()
	httpCli.MaxRetries = 2
	httpCli.BaseBackoff = 10 * time.Millisecond
	runner, err := NewRunner(cfg, httpCli)
	if err != nil {
		t.Fatalf("NewRunner failed: %v", err)
	}

	report, err := runner.Run(context.Background(), DemoDiff())
	if err != nil {
		t.Fatalf("expected graceful degradation, got error: %v", err)
	}

	if w1Attempts.Load() != 2 {
		t.Fatalf("expected worker-retry to succeed on 2nd attempt after 429, got %d attempts", w1Attempts.Load())
	}
	if !report.Degraded {
		t.Fatalf("expected report.Degraded == true when 2/3 workers failed/timed out")
	}
	if !strings.Contains(report.DegradedReason, "2/3 worker(s) unavailable") {
		t.Fatalf("unexpected DegradedReason: %q", report.DegradedReason)
	}

	var gotOK, gotTimeout, gotFailed int
	for _, st := range report.WorkerStatuses {
		switch st.Status {
		case "ok":
			gotOK++
		case "timeout":
			gotTimeout++
		case "failed":
			gotFailed++
		}
	}
	if gotOK != 1 || gotTimeout != 1 || gotFailed != 1 {
		t.Fatalf("expected 1 ok, 1 timeout, 1 failed; got %+v", report.WorkerStatuses)
	}
}

func TestRunnerRejectsMalformedChairmanJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req mockChatReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Model == "chairman-bad" {
			writeChatResponse(w, "Not JSON at all, just prose.")
			return
		}
		writeChatResponse(w, `{"verdict":"APPROVE","summary":"clean","findings":[]}`)
	}))
	defer srv.Close()

	cfg := Config{
		Workers:  []client.ModelConfig{{Model: "w1", BaseURL: srv.URL, TimeoutSec: 5}},
		Chairman: client.ModelConfig{Model: "chairman-bad", BaseURL: srv.URL, TimeoutSec: 5},
	}
	runner, err := NewRunner(cfg, client.NewOpenAIClient())
	if err != nil {
		t.Fatalf("NewRunner failed: %v", err)
	}

	_, err = runner.Run(context.Background(), DemoDiff())
	if err == nil || !strings.Contains(err.Error(), "validate chairman output") {
		t.Fatalf("expected chairman validation error, got: %v", err)
	}
}

func TestLoadConfigFromEnv(t *testing.T) {
	t.Setenv("MULTI_REVIEW_WORKERS", "deepseek-chat@https://api.deepseek.com/v1,qwen-plus@https://dashscope.aliyuncs.com/compatible-mode/v1")
	t.Setenv("MULTI_REVIEW_CHAIRMAN", "claude-sonnet-4.6@https://openrouter.ai/api/v1")

	cfg, err := LoadConfig("")
	if err != nil {
		t.Fatalf("LoadConfig from env failed: %v", err)
	}
	if len(cfg.Workers) != 2 {
		t.Fatalf("expected 2 workers, got %d", len(cfg.Workers))
	}
	if cfg.Workers[0].Model != "deepseek-chat" || cfg.Workers[0].BaseURL != "https://api.deepseek.com/v1" {
		t.Fatalf("unexpected worker[0]: %+v", cfg.Workers[0])
	}
	if cfg.Workers[0].Perspective != prompt.PerspectiveLogic || cfg.Workers[1].Perspective != prompt.PerspectiveConcurrency {
		t.Fatalf("expected default perspectives assigned, got %q and %q", cfg.Workers[0].Perspective, cfg.Workers[1].Perspective)
	}
	if cfg.Chairman.Model != "claude-sonnet-4.6" || cfg.Chairman.BaseURL != "https://openrouter.ai/api/v1" {
		t.Fatalf("unexpected chairman: %+v", cfg.Chairman)
	}
}
