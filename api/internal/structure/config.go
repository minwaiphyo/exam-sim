package structure

import (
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
func FromEnv(getenv func(string) string) *Pipeline {
	key := strings.TrimSpace(getenv("EXAMSIM_LLM_API_KEY"))
	if key == "" {
		return nil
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
	p.Parallel, _ = strconv.Atoi(getenv("EXAMSIM_LLM_PARALLEL"))
	if fallback := setting("EXAMSIM_LLM_FALLBACK_MODEL", DefaultFallbackModel); fallback != "none" && fallback != cfg.Model {
		fb := cfg
		fb.Model = fallback
		p.Fallback = NewMessagesModel(fb)
	}
	return p
}
