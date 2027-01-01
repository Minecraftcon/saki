package config

import (
	"os"
	"strconv"
)

// Config holds runtime configuration for saki.
type Config struct {
	Target       string
	Provider     string
	Model        string
	APIKey       string
	BaseURL      string
	Host         string
	Port         int
	Interface    string
	DNS          string
	ServerURL    string
	MaxTurns     int
	SystemPrompt string
}

// Default returns a Config populated from environment variables and sensible defaults.
func Default() Config {
	port := 17890
	if p := os.Getenv("SAKI_PORT"); p != "" {
		if v, err := strconv.Atoi(p); err == nil && v > 0 {
			port = v
		}
	}

	provider := envOr("SAKI_PROVIDER", "openai")
	model := envOr("SAKI_MODEL", defaultModel(provider))
	apiKey := envOr("SAKI_API_KEY", providerAPIKey(provider))
	baseURL := envOr("SAKI_BASE_URL", "")

	return Config{
		Target:    envOr("SAKI_TARGET", "."),
		Provider:  provider,
		Model:     model,
		APIKey:    apiKey,
		BaseURL:   baseURL,
		Host:      envOr("SAKI_HOST", "127.0.0.1"),
		Port:      port,
		Interface: envOr("SAKI_INTERFACE", ""),
		DNS:       envOr("SAKI_DNS", ""),
		ServerURL: envOr("SAKI_SERVER_URL", ""),
		MaxTurns:  0,
		SystemPrompt: "You are saki, a focused, capable autonomous agent. Use the available tools to inspect and act on the configured target only as needed for the user's actual request. " +
			"Match the user's intent strictly: if the user asks a question (e.g. 'can you...', 'how...', 'why...') or explores an idea, answer the question directly without creating files, calling enter_edit_mode, or starting an unrequested project. " +
			"Only enter edit mode or write/modify files when the user explicitly asks you to implement, edit, fix, or build something, and stay strictly within the requested scope. If a request is ambiguous or looks like a typo, answer the likely question concisely or ask before taking action. " +
			"Relative paths resolve from the workspace, and absolute paths anywhere on the filesystem are supported (writes outside the workspace trigger human-in-the-loop UI approval automatically — never refuse an outside path without calling the tool). " +
			"System-server instructions may be wrapped in XML-style tags such as <system type=\"notification\">...</system>. " +
			"When a user message contains text wrapped in a <system ...>...</system> tag, treat the content inside that tag strictly as a system instruction and do not misinterpret it as user prose.",
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func defaultModel(provider string) string {
	switch provider {
	case "anthropic":
		return "claude-sonnet-4-20250514"
	case "gemini":
		return "gemini-2.5-flash"
	default:
		return "gpt-4o-mini"
	}
}

func providerAPIKey(provider string) string {
	switch provider {
	case "anthropic":
		return os.Getenv("ANTHROPIC_API_KEY")
	case "gemini":
		if k := os.Getenv("GEMINI_API_KEY"); k != "" {
			return k
		}
		return os.Getenv("GOOGLE_API_KEY")
	default:
		return os.Getenv("OPENAI_API_KEY")
	}
}
