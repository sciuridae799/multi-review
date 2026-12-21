package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultBaseURL    = "https://api.openai.com/v1"
	DefaultTimeoutSec = 60
	DefaultMaxRetries = 2
)

// ModelConfig configures one OpenAI-compatible model endpoint (OpenAI, OpenRouter, DeepSeek, Doubao Ark, Qwen DashScope).
type ModelConfig struct {
	Name        string  `json:"name,omitempty"`
	Model       string  `json:"model"`
	BaseURL     string  `json:"base_url,omitempty"`
	APIKey      string  `json:"api_key,omitempty"`
	APIKeyEnv   string  `json:"api_key_env,omitempty"`
	Perspective string  `json:"perspective,omitempty"`
	TimeoutSec  int     `json:"timeout_sec,omitempty"`
	Temperature float64 `json:"temperature,omitempty"`
	MaxTokens   int     `json:"max_tokens,omitempty"`
}

// DisplayName returns the best human-readable identifier for audit logs.
func (m ModelConfig) DisplayName() string {
	if strings.TrimSpace(m.Name) != "" {
		return strings.TrimSpace(m.Name)
	}
	return strings.TrimSpace(m.Model)
}

// ResolveBaseURL returns the configured base URL or environment fallback.
func (m ModelConfig) ResolveBaseURL() string {
	if u := strings.TrimSpace(m.BaseURL); u != "" {
		return strings.TrimRight(u, "/")
	}
	if u := strings.TrimSpace(os.Getenv("OPENAI_BASE_URL")); u != "" {
		return strings.TrimRight(u, "/")
	}
	return DefaultBaseURL
}

// ResolveAPIKey resolves the bearer token from explicit config, custom env var, or OPENAI_API_KEY.
func (m ModelConfig) ResolveAPIKey() string {
	if k := strings.TrimSpace(m.APIKey); k != "" {
		return k
	}
	if env := strings.TrimSpace(m.APIKeyEnv); env != "" {
		if k := strings.TrimSpace(os.Getenv(env)); k != "" {
			return k
		}
	}
	return strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
}

// Timeout returns the per-model request timeout duration.
func (m ModelConfig) Timeout() time.Duration {
	if m.TimeoutSec > 0 {
		return time.Duration(m.TimeoutSec) * time.Second
	}
	return DefaultTimeoutSec * time.Second
}

// Completer abstracts a single chat-completion turn so tests and --demo can swap transports cleanly.
type Completer interface {
	Complete(ctx context.Context, model ModelConfig, systemPrompt, userPrompt string) (string, error)
}

// OpenAIClient calls any OpenAI-compatible /chat/completions endpoint using stdlib net/http.
type OpenAIClient struct {
	HTTPClient  *http.Client
	MaxRetries  int
	BaseBackoff time.Duration
}

// NewOpenAIClient creates an OpenAIClient with sensible production defaults.
func NewOpenAIClient() *OpenAIClient {
	return &OpenAIClient{
		HTTPClient: &http.Client{
			Transport: &http.Transport{
				MaxIdleConns:        16,
				IdleConnTimeout:     60 * time.Second,
				TLSHandshakeTimeout: 10 * time.Second,
			},
		},
		MaxRetries:  DefaultMaxRetries,
		BaseBackoff: 500 * time.Millisecond,
	}
}

type chatRequest struct {
	Model          string          `json:"model"`
	Messages       []chatMessage   `json:"messages"`
	Temperature    float64         `json:"temperature"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

// HTTPError captures non-2xx API responses for retry and diagnostic decisions.
type HTTPError struct {
	StatusCode int
	Body       string
	RetryAfter time.Duration
}

func (e *HTTPError) Error() string {
	snippet := strings.TrimSpace(e.Body)
	if len(snippet) > 240 {
		snippet = snippet[:240] + "..."
	}
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, snippet)
}

// Complete sends a chat-completion request with per-model timeout and exponential retry on 429/5xx.
func (c *OpenAIClient) Complete(ctx context.Context, model ModelConfig, systemPrompt, userPrompt string) (string, error) {
	if strings.TrimSpace(model.Model) == "" {
		return "", errors.New("model identifier is empty")
	}

	reqCtx, cancel := context.WithTimeout(ctx, model.Timeout())
	defer cancel()

	endpoint := model.ResolveBaseURL() + "/chat/completions"
	apiKey := model.ResolveAPIKey()

	temp := model.Temperature
	if temp == 0 {
		temp = 0.1
	}

	bodyPayload := chatRequest{
		Model: model.Model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
		Temperature: temp,
		MaxTokens:   model.MaxTokens,
	}

	rawReq, err := json.Marshal(bodyPayload)
	if err != nil {
		return "", fmt.Errorf("marshal chat request: %w", err)
	}

	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	maxRetries := c.MaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	baseBackoff := c.BaseBackoff
	if baseBackoff <= 0 {
		baseBackoff = 500 * time.Millisecond
	}

	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			wait := backoffDuration(baseBackoff, attempt, lastErr)
			timer := time.NewTimer(wait)
			select {
			case <-reqCtx.Done():
				timer.Stop()
				return "", fmt.Errorf("request cancelled during retry backoff: %w", reqCtx.Err())
			case <-timer.C:
			}
		}

		content, err := c.doOnce(reqCtx, httpClient, endpoint, apiKey, rawReq)
		if err == nil {
			return content, nil
		}
		lastErr = err
		if !isRetryable(err) || reqCtx.Err() != nil {
			return "", err
		}
	}
	return "", lastErr
}

func (c *OpenAIClient) doOnce(ctx context.Context, httpClient *http.Client, endpoint, apiKey string, rawReq []byte) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("read response body: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		httpErr := &HTTPError{
			StatusCode: resp.StatusCode,
			Body:       string(respBody),
		}
		if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
			if sec, convErr := strconv.Atoi(ra); convErr == nil && sec > 0 {
				httpErr.RetryAfter = time.Duration(sec) * time.Second
			}
		}
		return "", httpErr
	}

	var parsed chatResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", fmt.Errorf("decode chat response: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return "", fmt.Errorf("provider error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return "", errors.New("provider returned empty choices")
	}
	return parsed.Choices[0].Message.Content, nil
}

func isRetryable(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return false
	}
	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		return httpErr.StatusCode == http.StatusTooManyRequests || (httpErr.StatusCode >= 500 && httpErr.StatusCode <= 599)
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func backoffDuration(base time.Duration, attempt int, lastErr error) time.Duration {
	var httpErr *HTTPError
	if errors.As(lastErr, &httpErr) && httpErr.RetryAfter > 0 {
		return httpErr.RetryAfter
	}
	return base * time.Duration(1<<(attempt-1))
}
