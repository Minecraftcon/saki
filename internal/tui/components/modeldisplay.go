package components

import "strings"

// ModelDisplayMode controls how the active model name is displayed in
// compact chrome such as the status bar.
type ModelDisplayMode string

const (
	// ModelDisplayAuto chooses full, short, or hidden from terminal
	// capabilities (TERM) and screen width.
	ModelDisplayAuto ModelDisplayMode = "auto"
	// ModelDisplayFull shows the full model ID (clamped to budget).
	ModelDisplayFull ModelDisplayMode = "full"
	// ModelDisplayShort strips the provider prefix before rendering.
	ModelDisplayShort ModelDisplayMode = "short"
	// ModelDisplayHidden omits the model name.
	ModelDisplayHidden ModelDisplayMode = "hidden"
)

// TermClass groups TERM values by display capability.
type TermClass int

const (
	TermRich TermClass = iota
	TermBasic
	TermDumb
)

// ClassifyTerm classifies a TERM environment string.
func ClassifyTerm(term string) TermClass {
	t := strings.ToLower(strings.TrimSpace(term))
	switch t {
	case "", "dumb":
		return TermDumb
	case "linux", "vt100", "vt102", "cons25", "ansi":
		return TermBasic
	default:
		return TermRich
	}
}

// ShortenModelName returns a compact version of a model identifier by
// dropping any provider namespace prefix (e.g. "org/model" -> "model").
func ShortenModelName(model string) string {
	model = strings.TrimSpace(model)
	if idx := strings.LastIndex(model, "/"); idx >= 0 && idx+1 < len(model) {
		return model[idx+1:]
	}
	return model
}

// FormatModelName formats model to fit within maxWidth cells, adapting
// to termType, layout, and the requested ModelDisplayMode. Returns ""
// when the model name should be hidden.
func FormatModelName(model string, layout ScreenLayout, termType string, mode ModelDisplayMode, maxWidth int) string {
	model = strings.TrimSpace(model)
	if model == "" || maxWidth < 4 || mode == ModelDisplayHidden {
		return ""
	}
	if mode == "" {
		mode = ModelDisplayAuto
	}

	effective := mode
	if effective == ModelDisplayAuto {
		tc := ClassifyTerm(termType)
		switch {
		case tc == TermDumb:
			return ""
		case layout.Tiny && maxWidth < 12:
			return ""
		case layout.Tiny, layout.Compact, tc == TermBasic:
			effective = ModelDisplayShort
		default:
			effective = ModelDisplayFull
		}
	}

	candidate := model
	if effective == ModelDisplayShort {
		candidate = ShortenModelName(model)
	}
	if len([]rune(candidate)) > maxWidth && effective == ModelDisplayFull {
		candidate = ShortenModelName(model)
	}
	return ClampLine(candidate, maxWidth)
}

// RenderModelName renders the adaptive model name styled with the
// active theme, or "" when hidden.
func RenderModelName(theme Theme, model string, layout ScreenLayout, termType string, mode ModelDisplayMode, maxWidth int) string {
	text := FormatModelName(model, layout, termType, mode, maxWidth)
	if text == "" {
		return ""
	}
	return theme.Dim + text + Reset
}
