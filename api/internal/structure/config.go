package structure

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	DefaultBaseURL       = "https://api.commandcode.ai/provider"
	DefaultModel         = "claude-haiku-5-5"
	DefaultFallbackModel = "claude-sonnet-5-5"
)

// FromEnv builds the pipeline from EXAMSIM_LLM_* settings. It returns nil
// without an API key, which keeps the basic rule-based importer.
func FromEnv(getenv func(string) string) (*Pipeline, error) {
	key := strings.TrimSpace(getenv("EXAMSIM_LLM_API_KEY"))
	if key == "" {
		return nil, nil
	}
	base := strings.TrimSpace(getenv("EXAMSIM_LLM_BASE_URL"))
	if base == "" {
		base = DefaultBaseURL
	}
	setting := func(name, fallback string) string {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			return v
		}
		return fallback
	}
	cfg := MessagesConfig{APIKey: key, BaseURL: base, Model: setting("EXAMSIM_LLM_MODEL", DefaultModel), Effort: setting("EXAMSIM_LLM_EFFORT", "low")}
	if strings.Contains(base, "commandcode.ai") {
		cfg.SessionHeader = "CommandCode-Session-Id"
		if getenv("EXAMSIM_LLM_ZDR") == "true" {
			cfg.Headers = map[string]string{"x-cmd-zdr": "1"}
		}
	}
	p := &Pipeline{Model: NewMessagesModel(cfg)}
	if fallback := setting("EXAMSIM_LLM_FALLBACK_MODEL", DefaultFallbackModel); fallback != "none" && fallback != cfg.Model {
		fb := cfg
		fb.Model = fallback
		p.Fallback = NewMessagesModel(fb)
	}
	if v := getenv("EXAMSIM_LLM_PAGES_PER_CALL"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 20 {
			return nil, fmt.Errorf("EXAMSIM_LLM_PAGES_PER_CALL must be between 1 and 20")
		}
		p.PagesPerCall = n
	}
	if v := getenv("EXAMSIM_LLM_IMAGE_PIXELS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 600 || n > 2400 {
			return nil, fmt.Errorf("EXAMSIM_LLM_IMAGE_PIXELS must be between 600 and 2400")
		}
		p.ImagePixels = n
	}
	return p, nil
}
