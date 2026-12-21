package council

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/sciuridae799/multi-review/internal/client"
	"github.com/sciuridae799/multi-review/internal/prompt"
)

// Config defines the 1-chairman, N-worker multi-model review pipeline.
type Config struct {
	Workers   []client.ModelConfig `json:"workers"`
	Chairman  client.ModelConfig   `json:"chairman"`
	Seed      *int64               `json:"seed,omitempty"`
	ShowAudit bool                 `json:"show_audit,omitempty"`
}

// LoadConfig loads configuration from an optional JSON file and overlays MULTI_REVIEW_* environment variables.
func LoadConfig(path string) (Config, error) {
	var cfg Config
	if strings.TrimSpace(path) != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return Config{}, fmt.Errorf("read config %q: %w", path, err)
		}
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return Config{}, fmt.Errorf("parse config %q: %w", path, err)
		}
	}

	if envWorkers := strings.TrimSpace(os.Getenv("MULTI_REVIEW_WORKERS")); envWorkers != "" {
		parsed, err := parseWorkersEnv(envWorkers)
		if err != nil {
			return Config{}, fmt.Errorf("parse MULTI_REVIEW_WORKERS: %w", err)
		}
		cfg.Workers = parsed
	}

	if envChairman := strings.TrimSpace(os.Getenv("MULTI_REVIEW_CHAIRMAN")); envChairman != "" {
		parsed, err := parseModelSpec(envChairman)
		if err != nil {
			return Config{}, fmt.Errorf("parse MULTI_REVIEW_CHAIRMAN: %w", err)
		}
		cfg.Chairman = parsed
	}

	if err := cfg.ValidateAndNormalize(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// ValidateAndNormalize fills default adversarial perspectives and verifies required model fields.
func (c *Config) ValidateAndNormalize() error {
	if len(c.Workers) == 0 {
		return errors.New("no workers configured: pass --config, set MULTI_REVIEW_WORKERS, or run with --demo")
	}
	if strings.TrimSpace(c.Chairman.Model) == "" {
		return errors.New("no chairman configured: pass --config, set MULTI_REVIEW_CHAIRMAN, or run with --demo")
	}

	defaults := prompt.DefaultPerspectives()
	for i := range c.Workers {
		if strings.TrimSpace(c.Workers[i].Model) == "" {
			return fmt.Errorf("worker #%d has empty model field", i+1)
		}
		if strings.TrimSpace(c.Workers[i].Perspective) == "" {
			c.Workers[i].Perspective = defaults[i%len(defaults)]
		}
	}
	return nil
}

// parseWorkersEnv accepts either a JSON array of ModelConfig objects or a comma-separated list of
// "model" or "model@base_url" specs.
func parseWorkersEnv(raw string) ([]client.ModelConfig, error) {
	if strings.HasPrefix(raw, "[") {
		var list []client.ModelConfig
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			return nil, err
		}
		return list, nil
	}

	parts := strings.Split(raw, ",")
	out := make([]client.ModelConfig, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		mc, err := parseModelSpec(p)
		if err != nil {
			return nil, err
		}
		out = append(out, mc)
	}
	if len(out) == 0 {
		return nil, errors.New("empty worker list")
	}
	return out, nil
}

func parseModelSpec(raw string) (client.ModelConfig, error) {
	if strings.HasPrefix(raw, "{") {
		var mc client.ModelConfig
		if err := json.Unmarshal([]byte(raw), &mc); err != nil {
			return client.ModelConfig{}, err
		}
		return mc, nil
	}
	modelPart, baseURL, hasAt := strings.Cut(raw, "@")
	modelPart = strings.TrimSpace(modelPart)
	if modelPart == "" {
		return client.ModelConfig{}, fmt.Errorf("invalid model spec %q", raw)
	}
	mc := client.ModelConfig{Model: modelPart}
	if hasAt {
		mc.BaseURL = strings.TrimSpace(baseURL)
	}
	return mc, nil
}
