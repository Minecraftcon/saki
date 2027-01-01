package components

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"saki/internal/config"

	"github.com/gdamore/tcell/v2"
)

// RGB represents a 24-bit foreground color.
type RGB struct {
	R, G, B int
}

// Gradient applies a horizontal 24-bit foreground gradient across text.
func Gradient(text string, from, to RGB) string {
	rs := []rune(text)
	if len(rs) == 0 {
		return ""
	}
	if len(rs) == 1 {
		return fmt.Sprintf("\033[38;2;%d;%d;%dm%c%s", from.R, from.G, from.B, rs[0], Reset)
	}
	var sb strings.Builder
	denom := float64(len(rs) - 1)
	for i, r := range rs {
		t := float64(i) / denom
		cr := int(float64(from.R) + (float64(to.R)-float64(from.R))*t)
		cg := int(float64(from.G) + (float64(to.G)-float64(from.G))*t)
		cb := int(float64(from.B) + (float64(to.B)-float64(from.B))*t)
		fmt.Fprintf(&sb, "\033[38;2;%d;%d;%dm%c", cr, cg, cb, r)
	}
	sb.WriteString(Reset)
	return sb.String()
}

// Theme defines foreground component colors and a gradient pair (never alters terminal background).
type Theme struct {
	Name     string
	Base     tcell.Style
	GradFrom RGB
	GradTo   RGB
	Dim      string
	Bold     string
	Accent   string
	// ModelText/UserText are the (separate) foreground colors for
	// model-generated text and user-typed text in the transcript.
	// Empty/zero falls back to Accent (model) / Bold (user) — see
	// ModelTextColor/UserTextANSI.
	ModelText string
	UserText  string
	Border    string
	Error     string
	DiffAddFg string
	DiffAddBg string
	DiffDelFg string
	DiffDelBg string
	// TermBg is the optional background color (ANSI bg sequence) for
	// the split-terminal pane's default-background cells. Empty =
	// terminal default (no pane background).
	TermBg string
	// Glamour names the glamour base style for markdown rendering.
	// "original" is special: the untouched glamour dark style config,
	// with no palette recoloring or chroma override applied.
	Glamour string
	// ChromaStyle is the syntax-highlighting style (github.com/alecthomas/chroma)
	// used for markdown code blocks. Empty = resolve by theme name in the
	// chroma registry, else the default theme's style.
	ChromaStyle string
	// Raw RGB values behind Dim/Bold/Accent/Error/Border, for renderers
	// that need colors rather than ANSI strings (glamour markdown).
	DimRGB    RGB
	BoldRGB   RGB
	AccentRGB RGB
	// ModelTextRGB/UserTextRGB are the raw values behind
	// ModelText/UserText; zero means "fall back" (AccentRGB for
	// model text, BoldRGB for user text).
	ModelTextRGB RGB
	UserTextRGB  RGB
	ErrorRGB     RGB
	BorderRGB    RGB
	TermBgRGB    RGB
	Blocky       bool
	BlockyItems  []string
	BlockBgRGB   RGB
}

// BlockBgRGBFor returns the 24-bit background color for a blocky surface of
// the given kind ("user", "model", "command", "diff").
func (t Theme) BlockBgRGBFor(kind string) RGB {
	c := t.BlockBgRGB
	if c == (RGB{}) {
		base := t.TermBgRGB
		if base == (RGB{}) {
			base = RGB{20, 22, 28}
		}
		if t.AccentRGB != (RGB{}) {
			c = blendRGB(base, t.AccentRGB, 0.22)
		} else {
			c = RGB{38, 42, 54}
		}
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "user":
		if t.AccentRGB != (RGB{}) {
			return blendRGB(c, t.AccentRGB, 0.16)
		}
		return blendRGB(c, RGB{255, 255, 255}, 0.08)
	case "command":
		return blendRGB(c, RGB{12, 14, 18}, 0.24)
	default:
		return c
	}
}

// BlockBgANSIFor returns the SGR 24-bit background sequence for a blocky kind.
func (t Theme) BlockBgANSIFor(kind string) string {
	c := t.BlockBgRGBFor(kind)
	return fmt.Sprintf("\033[48;2;%d;%d;%dm", c.R, c.G, c.B)
}

// BlockBgANSI returns the SGR 24-bit background sequence for blocky surfaces.
func (t Theme) BlockBgANSI() string {
	return t.BlockBgANSIFor("")
}

// IsBlocky reports whether element kind ("command", "diff", "user", "reasoning")
// should render with OpenCode-style shaded blocks, honoring settings overrides
// ("appearance.blocky", "appearance.blocky_items") and theme defaults.
func (t Theme) IsBlocky(kind string) bool {
	vals := LoadSettings()
	enabled := t.Blocky
	if v, ok := vals["appearance.blocky"].(bool); ok {
		enabled = v
	}
	if !enabled {
		return false
	}
	items := t.BlockyItems
	if raw, ok := vals["appearance.blocky_items"].(string); ok && strings.TrimSpace(raw) != "" {
		items = strings.Split(raw, ",")
	}
	if len(items) == 0 {
		items = []string{"command", "diff"}
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	for _, it := range items {
		it = strings.ToLower(strings.TrimSpace(it))
		if it == "all" || it == "*" || it == kind {
			return true
		}
	}
	return false
}

// BlockInnerWidth returns the usable text width inside a blocky container of
// the given terminal width (accounting for left margin, bar, inner padding, and
// right margin).
func BlockInnerWidth(width int) int {
	if width < 10 {
		width = 80
	}
	innerW := width - 6
	if innerW < 4 {
		innerW = 4
	}
	return innerW
}

// reapplyBlockBg re-applies bg after any SGR sequence that resets attributes or
// background color (\033[0m, \033[m, \033[49m, \033[39;49m, \033[0;...m).
func reapplyBlockBg(text, bg string) string {
	if bg == "" || !strings.Contains(text, "\033[") {
		return text
	}
	var sb strings.Builder
	sb.Grow(len(text) + 32)
	for i := 0; i < len(text); i++ {
		if text[i] == '\033' && i+1 < len(text) && text[i+1] == '[' {
			j := i + 2
			for j < len(text) && !((text[j] >= 'A' && text[j] <= 'Z') || (text[j] >= 'a' && text[j] <= 'z')) {
				j++
			}
			if j < len(text) && text[j] == 'm' {
				params := text[i+2 : j]
				sb.WriteString(text[i : j+1])
				if sgrResetsBg(params) {
					sb.WriteString(bg)
				}
				i = j
				continue
			}
		}
		sb.WriteByte(text[i])
	}
	return sb.String()
}

func sgrResetsBg(params string) bool {
	if params == "" || params == "0" {
		return true
	}
	for _, p := range strings.Split(params, ";") {
		if p == "0" || p == "49" || p == "" {
			return true
		}
	}
	return false
}

// RenderBlockyLineWithBg formats a single line inside a solid OpenCode-style
// shaded block with a thick left accent bar and symmetric inner padding.
func RenderBlockyLineWithBg(t Theme, width int, barColor, bg, text string) string {
	if width < 10 {
		width = 80
	}
	if bg == "" {
		bg = t.BlockBgANSI()
	}
	if barColor == "" {
		barColor = t.Border
	}
	innerW := BlockInnerWidth(width)
	visLen := len(ParseANSILine(text, t.Base))
	if visLen > innerW {
		text = ClampANSI(text, innerW)
		visLen = len(ParseANSILine(text, t.Base))
	}
	pad := ""
	if visLen < innerW {
		pad = strings.Repeat(" ", innerW-visLen)
	}
	styledText := reapplyBlockBg(text, bg)
	return fmt.Sprintf("  %s%s▌%s%s %s%s %s\n", bg, barColor, Reset, bg, styledText, pad, Reset)
}

// RenderBlockyLine formats a single line inside a solid OpenCode-style shaded
// block with a thick left accent bar.
func RenderBlockyLine(t Theme, width int, barColor, text string) string {
	return RenderBlockyLineWithBg(t, width, barColor, t.BlockBgANSI(), text)
}

// RenderBlockyBlock renders a complete multi-line solid block with top and
// bottom shaded padding lines and per-kind surface tinting.
func RenderBlockyBlock(t Theme, width int, barColor, kind string, lines []string) string {
	bg := t.BlockBgANSIFor(kind)
	var sb strings.Builder
	sb.WriteString(RenderBlockyLineWithBg(t, width, barColor, bg, ""))
	for _, line := range lines {
		sb.WriteString(RenderBlockyLineWithBg(t, width, barColor, bg, line))
	}
	sb.WriteString(RenderBlockyLineWithBg(t, width, barColor, bg, ""))
	return sb.String()
}

// WrapRunes wraps plain text lines to at most width runes per line, preserving
// empty lines.
func WrapRunes(text string, width int) []string {
	if width < 4 {
		width = 4
	}
	var out []string
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		rs := []rune(raw)
		if len(rs) == 0 {
			out = append(out, "")
			continue
		}
		for len(rs) > width {
			out = append(out, string(rs[:width]))
			rs = rs[width:]
		}
		out = append(out, string(rs))
	}
	return out
}

// WrapANSI wraps text containing ANSI SGR sequences (\033[...m) to at most
// width visible runes per line without ever splitting an escape sequence.
func WrapANSI(s string, width int) []string {
	if width < 4 {
		width = 4
	}
	var out []string
	for _, raw := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		if !strings.Contains(raw, "\033[") {
			out = append(out, WrapRunes(raw, width)...)
			continue
		}
		var cur strings.Builder
		var activeSGR string
		vis := 0
		rs := []rune(raw)
		for i := 0; i < len(rs); i++ {
			if rs[i] == '\033' && i+1 < len(rs) && rs[i+1] == '[' {
				j := i + 2
				for j < len(rs) && !((rs[j] >= 'A' && rs[j] <= 'Z') || (rs[j] >= 'a' && rs[j] <= 'z')) {
					j++
				}
				if j < len(rs) {
					seq := string(rs[i : j+1])
					if rs[j] == 'm' {
						cur.WriteString(seq)
						if seq == "\033[0m" || seq == "\033[m" {
							activeSGR = ""
						} else {
							activeSGR += seq
						}
					}
					i = j
					continue
				}
			}
			if vis >= width {
				if activeSGR != "" {
					cur.WriteString(Reset)
				}
				out = append(out, cur.String())
				cur.Reset()
				if activeSGR != "" {
					cur.WriteString(activeSGR)
				}
				vis = 0
			}
			cur.WriteRune(rs[i])
			vis++
		}
		out = append(out, cur.String())
	}
	return out
}

// blendRGB mixes a toward b by amt (0 = a, 1 = b).
func blendRGB(a, b RGB, amt float64) RGB {
	mix := func(x, y int) int { return int(float64(x) + (float64(y)-float64(x))*amt) }
	return RGB{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B)}
}

// lightenModelText lightens a model-text color by blending it halfway
// toward the theme's bold (near-white) color — model output read
// noticeably darker than user text when it used the raw accent.
func lightenModelText(accent, bold RGB) RGB {
	if bold == (RGB{}) {
		bold = RGB{255, 255, 255}
	}
	return blendRGB(accent, bold, 0.5)
}

// ModelTextColor returns the effective model-text color: the theme's
// explicit ModelTextRGB if set, else AccentRGB lightened halfway
// toward BoldRGB, else GradFrom.
func (t Theme) ModelTextColor() RGB {
	if t.ModelTextRGB != (RGB{}) {
		return t.ModelTextRGB
	}
	if t.AccentRGB != (RGB{}) {
		return lightenModelText(t.AccentRGB, t.BoldRGB)
	}
	return t.GradFrom
}

// UserTextColor returns the effective user-text color: the theme's
// explicit UserTextRGB if set, else BoldRGB, else AccentRGB.
func (t Theme) UserTextColor() RGB {
	if t.UserTextRGB != (RGB{}) {
		return t.UserTextRGB
	}
	if t.BoldRGB != (RGB{}) {
		return t.BoldRGB
	}
	return t.AccentRGB
}

// UserTextANSI returns the effective user-text ANSI sequence: the
// explicit UserText if set, else the truecolor form of
// UserTextColor, else Accent.
func (t Theme) UserTextANSI() string {
	if t.UserText != "" {
		return t.UserText
	}
	if c := t.UserTextColor(); c != (RGB{}) {
		return fgANSI(c)
	}
	return t.Accent
}

// Gradient applies this theme's gradient to text.
func (t Theme) Gradient(text string) string {
	return Gradient(text, t.GradFrom, t.GradTo)
}

var Themes = []Theme{
	{
		Name:         "default",
		Base:         tcell.StyleDefault,
		GradFrom:     RGB{220, 220, 220},
		GradTo:       RGB{140, 140, 140},
		Dim:          "\033[2m",
		Bold:         "\033[1m",
		Accent:       "\033[37m",
		ModelText:    "\033[37m",
		UserText:     "\033[37m",
		Border:       "\033[2m",
		Error:        "\033[31m",
		DiffAddFg:    "\033[38;2;166;227;161m",
		DiffAddBg:    "\033[48;2;24;42;28m",
		DiffDelFg:    "\033[38;2;243;139;168m",
		DiffDelBg:    "\033[48;2;48;24;30m",
		Glamour:      "original",
		ChromaStyle:  "github-dark",
		DimRGB:       RGB{140, 140, 140},
		BoldRGB:      RGB{220, 220, 220},
		AccentRGB:    RGB{220, 220, 220},
		ModelTextRGB: RGB{220, 220, 220},
		UserTextRGB:  RGB{220, 220, 220},
		ErrorRGB:     RGB{229, 80, 80},
		BorderRGB:    RGB{140, 140, 140},
	},
	{
		Name:         "opencode-dark",
		Base:         tcell.StyleDefault,
		GradFrom:     RGB{122, 162, 247},
		GradTo:       RGB{187, 154, 247},
		Dim:          "\033[38;2;130;137;160m",
		Bold:         "\033[1;38;2;235;238;248m",
		Accent:       "\033[38;2;122;162;247m",
		ModelText:    "\033[38;2;178;200;247m",
		UserText:     "\033[38;2;235;238;248m",
		Border:       "\033[38;2;86;95;137m",
		Error:        "\033[38;2;247;118;142m",
		DiffAddFg:    "\033[38;2;158;206;106m",
		DiffAddBg:    "\033[48;2;28;42;34m",
		DiffDelFg:    "\033[38;2;247;118;142m",
		DiffDelBg:    "\033[48;2;50;26;34m",
		Glamour:      "dark",
		ChromaStyle:  "tokyonight-night",
		DimRGB:       RGB{130, 137, 160},
		BoldRGB:      RGB{235, 238, 248},
		AccentRGB:    RGB{122, 162, 247},
		ModelTextRGB: RGB{178, 200, 247},
		UserTextRGB:  RGB{235, 238, 248},
		ErrorRGB:     RGB{247, 118, 142},
		BorderRGB:    RGB{86, 95, 137},
		Blocky:       true,
		BlockyItems:  []string{"command", "diff", "user", "model"},
		BlockBgRGB:   RGB{36, 42, 58},
	},
	{
		Name:         "nord",
		Base:         tcell.StyleDefault,
		GradFrom:     RGB{136, 192, 208},
		GradTo:       RGB{129, 161, 193},
		Dim:          "\033[38;2;120;140;166m",
		Bold:         "\033[1;38;2;229;233;240m",
		Accent:       "\033[38;2;136;192;208m",
		ModelText:    "\033[38;2;182;212;224m",
		UserText:     "\033[38;2;229;233;240m",
		Border:       "\033[38;2;94;129;172m",
		Error:        "\033[38;2;191;97;106m",
		DiffAddFg:    "\033[38;2;136;192;208m",
		DiffAddBg:    "\033[48;2;28;42;52m",
		DiffDelFg:    "\033[38;2;235;203;139m",
		DiffDelBg:    "\033[48;2;48;40;26m",
		Glamour:      "dark",
		ChromaStyle:  "nord",
		DimRGB:       RGB{120, 140, 166},
		BoldRGB:      RGB{229, 233, 240},
		AccentRGB:    RGB{136, 192, 208},
		ModelTextRGB: RGB{182, 212, 224},
		UserTextRGB:  RGB{229, 233, 240},
		ErrorRGB:     RGB{191, 97, 106},
		BorderRGB:    RGB{94, 129, 172},
	},
	{
		Name:         "catppuccin",
		Base:         tcell.StyleDefault,
		GradFrom:     RGB{203, 166, 247},
		GradTo:       RGB{137, 180, 250},
		Dim:          "\033[38;2;147;153;178m",
		Bold:         "\033[1;38;2;245;224;220m",
		Accent:       "\033[38;2;137;180;250m",
		ModelText:    "\033[38;2;191;202;235m",
		UserText:     "\033[38;2;245;224;220m",
		Border:       "\033[38;2;116;199;236m",
		Error:        "\033[38;2;243;139;168m",
		DiffAddFg:    "\033[38;2;166;227;161m",
		DiffAddBg:    "\033[48;2;30;44;38m",
		DiffDelFg:    "\033[38;2;243;139;168m",
		DiffDelBg:    "\033[48;2;52;28;40m",
		Glamour:      "dark",
		ChromaStyle:  "catppuccin-mocha",
		DimRGB:       RGB{147, 153, 178},
		BoldRGB:      RGB{245, 224, 220},
		AccentRGB:    RGB{137, 180, 250},
		ModelTextRGB: RGB{191, 202, 235},
		UserTextRGB:  RGB{245, 224, 220},
		ErrorRGB:     RGB{243, 139, 168},
		BorderRGB:    RGB{116, 199, 236},
	},
	{
		Name:         "opencode-carbon",
		Base:         tcell.StyleDefault,
		GradFrom:     RGB{125, 207, 255},
		GradTo:       RGB{224, 175, 104},
		Dim:          "\033[38;2;140;140;148m",
		Bold:         "\033[1;38;2;242;242;246m",
		Accent:       "\033[38;2;125;207;255m",
		ModelText:    "\033[38;2;183;224;250m",
		UserText:     "\033[38;2;242;242;246m",
		Border:       "\033[38;2;88;90;100m",
		Error:        "\033[38;2;255;158;100m",
		DiffAddFg:    "\033[38;2;125;207;255m",
		DiffAddBg:    "\033[48;2;24;36;48m",
		DiffDelFg:    "\033[38;2;242;196;114m",
		DiffDelBg:    "\033[48;2;46;38;22m",
		Glamour:      "dark",
		ChromaStyle:  "github-dark",
		DimRGB:       RGB{140, 140, 148},
		BoldRGB:      RGB{242, 242, 246},
		AccentRGB:    RGB{125, 207, 255},
		ModelTextRGB: RGB{183, 224, 250},
		UserTextRGB:  RGB{242, 242, 246},
		ErrorRGB:     RGB{255, 158, 100},
		BorderRGB:    RGB{88, 90, 100},
		Blocky:       true,
		BlockyItems:  []string{"all"},
		BlockBgRGB:   RGB{34, 37, 46},
	},
	{
		Name:         "colorblind",
		Base:         tcell.StyleDefault,
		GradFrom:     RGB{86, 180, 233},
		GradTo:       RGB{230, 159, 0},
		Dim:          "\033[38;2;148;156;168m",
		Bold:         "\033[1;38;2;244;246;250m",
		Accent:       "\033[38;2;86;180;233m",
		ModelText:    "\033[38;2;186;220;242m",
		UserText:     "\033[38;2;244;246;250m",
		Border:       "\033[38;2;104;128;152m",
		Error:        "\033[38;2;230;159;0m",
		DiffAddFg:    "\033[38;2;86;180;233m",
		DiffAddBg:    "\033[48;2;22;40;54m",
		DiffDelFg:    "\033[38;2;230;159;0m",
		DiffDelBg:    "\033[48;2;52;36;16m",
		Glamour:      "dark",
		ChromaStyle:  "nord",
		DimRGB:       RGB{148, 156, 168},
		BoldRGB:      RGB{244, 246, 250},
		AccentRGB:    RGB{86, 180, 233},
		ModelTextRGB: RGB{186, 220, 242},
		UserTextRGB:  RGB{244, 246, 250},
		ErrorRGB:     RGB{230, 159, 0},
		BorderRGB:    RGB{104, 128, 152},
	},
	{
		Name:         "ember",
		Base:         tcell.StyleDefault,
		GradFrom:     RGB{250, 179, 135},
		GradTo:       RGB{243, 139, 168},
		Dim:          "\033[38;2;156;134;126m",
		Bold:         "\033[1;38;2;255;236;224m",
		Accent:       "\033[38;2;250;179;135m",
		ModelText:    "\033[38;2;252;207;179m",
		UserText:     "\033[38;2;255;236;224m",
		Border:       "\033[38;2;196;118;108m",
		Error:        "\033[38;2;235;90;110m",
		DiffAddFg:    "\033[38;2;242;196;114m",
		DiffAddBg:    "\033[48;2;46;38;22m",
		DiffDelFg:    "\033[38;2;203;166;247m",
		DiffDelBg:    "\033[48;2;42;28;52m",
		Glamour:      "dark",
		ChromaStyle:  "dracula",
		DimRGB:       RGB{156, 134, 126},
		BoldRGB:      RGB{255, 236, 224},
		AccentRGB:    RGB{250, 179, 135},
		ModelTextRGB: RGB{252, 207, 179},
		UserTextRGB:  RGB{255, 236, 224},
		ErrorRGB:     RGB{235, 90, 110},
		BorderRGB:    RGB{196, 118, 108},
	},
}

// ThemeByName returns the matching theme, falling back to "default".
// A custom theme from ~/.config/saki/themes/*.json shadows a built-in of
// the same name.
func ThemeByName(name string) Theme {
	ensureCustomThemesLoaded()
	customMu.RLock()
	defer customMu.RUnlock()
	for _, t := range customThemes {
		if t.Name == name {
			return t
		}
	}
	for _, t := range Themes {
		if t.Name == name {
			return t
		}
	}
	return Themes[0]
}

// ThemeNames returns all registered theme names in order: built-ins first
// (a shadowing custom theme keeps the built-in's slot), then any remaining
// custom themes in file order. Names are unique.
func ThemeNames() []string {
	ensureCustomThemesLoaded()
	customMu.RLock()
	defer customMu.RUnlock()
	seen := make(map[string]bool, len(Themes)+len(customThemes))
	out := make([]string, 0, len(Themes)+len(customThemes))
	for _, t := range Themes {
		if !seen[t.Name] {
			seen[t.Name] = true
			out = append(out, t.Name)
		}
	}
	for _, t := range customThemes {
		if !seen[t.Name] {
			seen[t.Name] = true
			out = append(out, t.Name)
		}
	}
	return out
}

var (
	customMu           sync.RWMutex
	customThemes       []Theme
	customThemesLoaded bool
)

// CustomThemesDir returns ~/.config/saki/themes.
func CustomThemesDir() (string, error) {
	dir, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "themes"), nil
}

func ensureCustomThemesLoaded() {
	customMu.RLock()
	loaded := customThemesLoaded
	customMu.RUnlock()
	if loaded {
		return
	}
	_, _ = ReloadCustomThemes()
}

// ReloadCustomThemes (re)scans ~/.config/saki/themes/*.json and replaces the
// registered custom themes. It is called lazily on first use; call it again
// to pick up files added while saki is running.
func ReloadCustomThemes() ([]Theme, error) {
	dir, err := CustomThemesDir()
	if err != nil {
		return nil, err
	}
	themes, err := LoadCustomThemesFromDir(dir)
	customMu.Lock()
	customThemes = themes
	customThemesLoaded = true
	customMu.Unlock()
	return themes, err
}

// themeFile is the on-disk JSON format for a custom theme. Only the six base
// colors are required; the four diff colors are optional and fall back to
// the "default" theme individually.
type themeFile struct {
	Name     string          `json:"name"`
	GradFrom json.RawMessage `json:"grad_from"`
	GradTo   json.RawMessage `json:"grad_to"`
	Dim      json.RawMessage `json:"dim"`
	Bold     json.RawMessage `json:"bold"`
	Accent   json.RawMessage `json:"accent"`
	Error    json.RawMessage `json:"error"`
	Border   json.RawMessage `json:"border,omitempty"` // optional; defaults to dim
	// ModelText/UserText optionally override the model- and user-text
	// colors independently. Omitted model_text falls back to accent
	// lightened halfway toward bold (output text reads too dark at
	// the raw accent on small screens), omitted user_text falls back
	// to bold. Defining both with the same color explicitly is allowed.
	ModelText json.RawMessage `json:"model_text,omitempty"`
	UserText  json.RawMessage `json:"user_text,omitempty"`
	DiffAddFg json.RawMessage `json:"diff_add_fg,omitempty"`
	DiffAddBg json.RawMessage `json:"diff_add_bg,omitempty"`
	DiffDelFg json.RawMessage `json:"diff_del_fg,omitempty"`
	DiffDelBg json.RawMessage `json:"diff_del_bg,omitempty"`
	TermBg    json.RawMessage `json:"term_bg,omitempty"`
	Glamour   string          `json:"glamour,omitempty"`
	// ChromaStyle optionally names a chroma syntax style for code
	// blocks; empty resolves by theme name, else the default theme's.
	ChromaStyle string `json:"chroma_style,omitempty"`
}

// ParseThemeFile parses one custom-theme JSON document. fallback supplies
// values for omitted optional fields (usually the "default" theme).
func ParseThemeFile(data []byte, fallback Theme) (Theme, error) {
	var f themeFile
	if err := json.Unmarshal(data, &f); err != nil {
		return Theme{}, err
	}
	name := strings.TrimSpace(f.Name)
	if name == "" {
		return Theme{}, errors.New("theme: missing \"name\"")
	}
	if strings.ContainsAny(name, `/\`) {
		return Theme{}, fmt.Errorf("theme %q: name must not contain path separators", name)
	}

	required := []struct {
		field string
		raw   json.RawMessage
	}{
		{"grad_from", f.GradFrom},
		{"grad_to", f.GradTo},
		{"dim", f.Dim},
		{"bold", f.Bold},
		{"accent", f.Accent},
		{"error", f.Error},
	}
	colors := make(map[string]RGB, len(required))
	for _, r := range required {
		c, set, err := parseThemeColor(r.raw)
		if err != nil {
			return Theme{}, fmt.Errorf("theme %q: %s: %w", name, r.field, err)
		}
		if !set {
			return Theme{}, fmt.Errorf("theme %q: missing required color %q", name, r.field)
		}
		colors[r.field] = c
	}

	optional := []struct {
		field string
		raw   json.RawMessage
		def   string
	}{
		{"diff_add_fg", f.DiffAddFg, fallback.DiffAddFg},
		{"diff_add_bg", f.DiffAddBg, fallback.DiffAddBg},
		{"diff_del_fg", f.DiffDelFg, fallback.DiffDelFg},
		{"diff_del_bg", f.DiffDelBg, fallback.DiffDelBg},
	}
	diff := make(map[string]string, len(optional))
	for _, o := range optional {
		c, set, err := parseThemeColor(o.raw)
		if err != nil {
			return Theme{}, fmt.Errorf("theme %q: %s: %w", name, o.field, err)
		}
		if !set {
			diff[o.field] = o.def
			continue
		}
		if strings.HasSuffix(o.field, "_bg") {
			diff[o.field] = bgANSI(c)
		} else {
			diff[o.field] = fgANSI(c)
		}
	}

	// Model/user text colors: explicitly defined values win (even if
	// both are the same color); omitted ones fall back to accent/bold.
	modelTextRGB := lightenModelText(colors["accent"], colors["bold"])
	if c, set, err := parseThemeColor(f.ModelText); err != nil {
		return Theme{}, fmt.Errorf("theme %q: model_text: %w", name, err)
	} else if set {
		modelTextRGB = c
	}
	userTextRGB := colors["bold"]
	if c, set, err := parseThemeColor(f.UserText); err != nil {
		return Theme{}, fmt.Errorf("theme %q: user_text: %w", name, err)
	} else if set {
		userTextRGB = c
	}

	border := fgANSI(colors["dim"])
	borderRGB := colors["dim"]
	if c, set, err := parseThemeColor(f.Border); err != nil {
		return Theme{}, fmt.Errorf("theme %q: border: %w", name, err)
	} else if set {
		border = fgANSI(c)
		borderRGB = c
	}

	termBgRGB := fallback.TermBgRGB
	if c, set, err := parseThemeColor(f.TermBg); err != nil {
		return Theme{}, fmt.Errorf("theme %q: term_bg: %w", name, err)
	} else if set {
		termBgRGB = c
	}
	termBg := fallback.TermBg
	if termBgRGB != (RGB{}) {
		termBg = bgANSI(termBgRGB)
	}

	glamour := strings.TrimSpace(f.Glamour)
	if glamour == "" {
		glamour = "dark"
	}
	return Theme{
		Name:         name,
		Base:         tcell.StyleDefault,
		GradFrom:     colors["grad_from"],
		GradTo:       colors["grad_to"],
		Dim:          fgANSI(colors["dim"]),
		Bold:         fgBoldANSI(colors["bold"]),
		Accent:       fgANSI(colors["accent"]),
		ModelText:    fgANSI(modelTextRGB),
		UserText:     fgANSI(userTextRGB),
		Border:       border,
		Error:        fgANSI(colors["error"]),
		DiffAddFg:    diff["diff_add_fg"],
		DiffAddBg:    diff["diff_add_bg"],
		DiffDelFg:    diff["diff_del_fg"],
		DiffDelBg:    diff["diff_del_bg"],
		TermBg:       termBg,
		TermBgRGB:    termBgRGB,
		Glamour:      glamour,
		ChromaStyle:  strings.TrimSpace(f.ChromaStyle),
		DimRGB:       colors["dim"],
		BoldRGB:      colors["bold"],
		AccentRGB:    colors["accent"],
		ModelTextRGB: modelTextRGB,
		UserTextRGB:  userTextRGB,
		ErrorRGB:     colors["error"],
		BorderRGB:    borderRGB,
	}, nil
}

// parseThemeColor accepts "#rrggbb", "rrggbb", "#rgb", or [r,g,b] with each
// component in 0-255. An absent/null value reports set=false.
func parseThemeColor(raw json.RawMessage) (RGB, bool, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return RGB{}, false, nil
	}
	if strings.HasPrefix(s, "[") {
		var parts []int
		if err := json.Unmarshal(raw, &parts); err != nil {
			return RGB{}, false, err
		}
		if len(parts) != 3 {
			return RGB{}, false, fmt.Errorf("expected 3 components [r,g,b], got %d", len(parts))
		}
		for _, p := range parts {
			if p < 0 || p > 255 {
				return RGB{}, false, fmt.Errorf("component %d out of range 0-255", p)
			}
		}
		return RGB{parts[0], parts[1], parts[2]}, true, nil
	}
	var hex string
	if err := json.Unmarshal(raw, &hex); err != nil {
		return RGB{}, false, fmt.Errorf("expected hex string or [r,g,b] array")
	}
	hex = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(hex), "#"))
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 {
		return RGB{}, false, fmt.Errorf("invalid hex color %q: want #rrggbb", hex)
	}
	var rgb [3]int
	for i := range rgb {
		v, err := strconv.ParseInt(hex[i*2:i*2+2], 16, 32)
		if err != nil {
			return RGB{}, false, fmt.Errorf("invalid hex color %q", hex)
		}
		rgb[i] = int(v)
	}
	return RGB{rgb[0], rgb[1], rgb[2]}, true, nil
}

func fgANSI(c RGB) string     { return fmt.Sprintf("\033[38;2;%d;%d;%dm", c.R, c.G, c.B) }
func fgBoldANSI(c RGB) string { return fmt.Sprintf("\033[1;38;2;%d;%d;%dm", c.R, c.G, c.B) }
func bgANSI(c RGB) string     { return fmt.Sprintf("\033[48;2;%d;%d;%dm", c.R, c.G, c.B) }

// ParseHexRGB parses "#rrggbb", "rrggbb", or "#rgb" into RGB.
func ParseHexRGB(s string) (RGB, bool) {
	hex := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 {
		return RGB{}, false
	}
	var rgb [3]int
	for i := range rgb {
		v, err := strconv.ParseInt(hex[i*2:i*2+2], 16, 32)
		if err != nil {
			return RGB{}, false
		}
		rgb[i] = int(v)
	}
	return RGB{rgb[0], rgb[1], rgb[2]}, true
}

// TermBgANSI returns the pane background ANSI sequence ("" = unset).
func (t Theme) TermBgANSI() string {
	if t.TermBg != "" {
		return t.TermBg
	}
	if t.TermBgRGB != (RGB{}) {
		return bgANSI(t.TermBgRGB)
	}
	return ""
}

// TermBgCode returns the SGR parameter code inside TermBgANSI
// (e.g. "48;2;26;27;38"), for merging into per-cell SGR sequences.
func (t Theme) TermBgCode() string {
	seq := t.TermBgANSI()
	const pre = "\033["
	if !strings.HasPrefix(seq, pre) || !strings.HasSuffix(seq, "m") {
		return ""
	}
	return seq[len(pre) : len(seq)-1]
}

// WithTermBgHex returns a copy of the theme with the terminal-pane
// background set from a hex color. Empty hex clears any background;
// an invalid hex leaves the theme unchanged.
func (t Theme) WithTermBgHex(hex string) Theme {
	if strings.TrimSpace(hex) == "" {
		t.TermBg = ""
		t.TermBgRGB = RGB{}
		return t
	}
	c, ok := ParseHexRGB(hex)
	if !ok {
		return t
	}
	t.TermBgRGB = c
	t.TermBg = bgANSI(c)
	return t
}

// LoadCustomThemesFromDir loads every *.json theme in dir, in filename
// order. A missing directory yields no themes and no error. Files that are
// malformed, missing required colors, or duplicate an earlier theme name are
// skipped; their errors are joined and returned alongside the valid themes.
func LoadCustomThemesFromDir(dir string) ([]Theme, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	var (
		themes []Theme
		errs   []error
		seen   = make(map[string]bool)
	)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		// Files may omit "name"; fall back to the file name.
		var probe struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(data, &probe)
		if strings.TrimSpace(probe.Name) == "" {
			probe.Name = strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			patched, merr := injectThemeName(data, probe.Name)
			if merr != nil {
				errs = append(errs, fmt.Errorf("%s: %w", e.Name(), merr))
				continue
			}
			data = patched
		}
		t, err := ParseThemeFile(data, Themes[0])
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", e.Name(), err))
			continue
		}
		if seen[t.Name] {
			errs = append(errs, fmt.Errorf("%s: duplicate theme name %q", e.Name(), t.Name))
			continue
		}
		seen[t.Name] = true
		themes = append(themes, t)
	}
	return themes, errors.Join(errs...)
}

func injectThemeName(data []byte, name string) ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = make(map[string]json.RawMessage)
	}
	b, err := json.Marshal(name)
	if err != nil {
		return nil, err
	}
	m["name"] = b
	return json.Marshal(m)
}

// ThemePreviewLines returns sample lines rendered in the given theme with gradients.
func ThemePreviewLines(t Theme) []string {
	rule := t.Gradient("────────────────────────────────────────")
	return []string{
		t.Gradient("saki") + " " + t.Dim + "(theme preview)" + Reset,
		rule,
		t.Accent + "│ " + Reset + "inspect internal/tui/tui.go",
		"  " + t.Dim + "·" + Reset + " Read " + t.Dim + "tui.go L1-48" + Reset,
		"  " + t.Error + "× Failed" + Reset + " " + t.Dim + "go test ./..." + Reset,
		t.Bold + "> " + Reset + t.UserTextANSI() + "ready" + Reset,
		rule,
	}
}

type themeModule struct{}

func (themeModule) Name() string { return "themes" }
func (themeModule) Settings() []SettingItem {
	return []SettingItem{
		{
			Key:      "appearance.theme",
			Label:    "Theme",
			Category: "Appearance",
			Kind:     SettingSelect,
			Options:  ThemeNames(),
			Default:  "default",
		},
	}
}

type themeJSON struct {
	Name        string `json:"name"`
	GradFrom    [3]int `json:"grad_from"`
	GradTo      [3]int `json:"grad_to"`
	Dim         string `json:"dim"`
	Bold        string `json:"bold"`
	Accent      string `json:"accent"`
	ModelText   string `json:"model_text"`
	UserText    string `json:"user_text"`
	Error       string `json:"error"`
	DiffAddFg   string `json:"diff_add_fg"`
	DiffAddBg   string `json:"diff_add_bg"`
	DiffDelFg   string `json:"diff_del_fg"`
	DiffDelBg   string `json:"diff_del_bg"`
	TermBg      string   `json:"term_bg"`
	BlockBg     string   `json:"block_bg"`
	Blocky      *bool    `json:"blocky"`
	BlockyItems []string `json:"blocky_items"`
	ChromaStyle string   `json:"chroma_style"`
}

func hexANSI(hex string, bg, bold bool, fallback string) string {
	h := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(h) != 6 {
		return fallback
	}
	r, err1 := strconv.ParseInt(h[0:2], 16, 32)
	g, err2 := strconv.ParseInt(h[2:4], 16, 32)
	b, err3 := strconv.ParseInt(h[4:6], 16, 32)
	if err1 != nil || err2 != nil || err3 != nil {
		return fallback
	}
	mode := 38
	if bg {
		mode = 48
	}
	if bold {
		return fmt.Sprintf("\033[1;%d;2;%d;%d;%dm", mode, r, g, b)
	}
	return fmt.Sprintf("\033[%d;2;%d;%d;%dm", mode, r, g, b)
}

func loadCustomThemes() {
	dir, err := config.Dir()
	if err != nil {
		return
	}
	entries, err := os.ReadDir(filepath.Join(dir, "themes"))
	if err != nil {
		return
	}
	def := Themes[0]
	rgbOr := func(hex string, fallback RGB) RGB {
		c, set, _ := parseThemeColor(json.RawMessage(strconv.Quote(hex)))
		if !set {
			return fallback
		}
		return c
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, "themes", e.Name()))
		if err != nil {
			continue
		}
		var tj themeJSON
		if json.Unmarshal(data, &tj) != nil || tj.Name == "" {
			continue
		}
		modelRGB := rgbOr(tj.ModelText, lightenModelText(rgbOr(tj.Accent, def.AccentRGB), rgbOr(tj.Bold, def.BoldRGB)))
		userRGB := rgbOr(tj.UserText, rgbOr(tj.Bold, def.BoldRGB))
		blocky := def.Blocky
		if tj.Blocky != nil {
			blocky = *tj.Blocky
		}
		Themes = append(Themes, Theme{
			Name:         tj.Name,
			Base:         tcell.StyleDefault,
			GradFrom:     RGB{tj.GradFrom[0], tj.GradFrom[1], tj.GradFrom[2]},
			GradTo:       RGB{tj.GradTo[0], tj.GradTo[1], tj.GradTo[2]},
			Dim:          hexANSI(tj.Dim, false, false, def.Dim),
			Bold:         hexANSI(tj.Bold, false, true, def.Bold),
			Accent:       hexANSI(tj.Accent, false, false, def.Accent),
			ModelText:    fgANSI(modelRGB),
			UserText:     fgANSI(userRGB),
			Border:       hexANSI(tj.Dim, false, false, def.Border),
			Error:        hexANSI(tj.Error, false, false, def.Error),
			DiffAddFg:    hexANSI(tj.DiffAddFg, false, false, def.DiffAddFg),
			DiffAddBg:    hexANSI(tj.DiffAddBg, true, false, def.DiffAddBg),
			DiffDelFg:    hexANSI(tj.DiffDelFg, false, false, def.DiffDelFg),
			DiffDelBg:    hexANSI(tj.DiffDelBg, true, false, def.DiffDelBg),
			TermBg:       hexANSI(tj.TermBg, true, false, def.TermBg),
			TermBgRGB:    rgbOr(tj.TermBg, def.TermBgRGB),
			Blocky:       blocky,
			BlockyItems:  tj.BlockyItems,
			BlockBgRGB:   rgbOr(tj.BlockBg, RGB{}),
			Glamour:      "dark",
			ChromaStyle:  tj.ChromaStyle,
			DimRGB:       rgbOr(tj.Dim, def.DimRGB),
			BoldRGB:      rgbOr(tj.Bold, def.BoldRGB),
			AccentRGB:    rgbOr(tj.Accent, def.AccentRGB),
			ModelTextRGB: modelRGB,
			UserTextRGB:  userRGB,
			ErrorRGB:     rgbOr(tj.Error, def.ErrorRGB),
			BorderRGB:    rgbOr(tj.Dim, def.BorderRGB),
		})
	}
}

func init() {
	loadCustomThemes()
	RegisterModule(themeModule{})
}
