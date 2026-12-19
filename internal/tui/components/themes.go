package components

import (
	"fmt"
	"strings"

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
	Name      string
	Base      tcell.Style
	GradFrom  RGB
	GradTo    RGB
	Dim       string
	Bold      string
	Accent    string
	Border    string
	Error     string
	DiffAddFg string
	DiffAddBg string
	DiffDelFg string
	DiffDelBg string
	Glamour   string
}

// Gradient applies this theme's gradient to text.
func (t Theme) Gradient(text string) string {
	return Gradient(text, t.GradFrom, t.GradTo)
}

var Themes = []Theme{
	{
		Name:      "default",
		Base:      tcell.StyleDefault,
		GradFrom:  RGB{220, 220, 220},
		GradTo:    RGB{140, 140, 140},
		Dim:       "\033[2m",
		Bold:      "\033[1m",
		Accent:    "\033[37m",
		Border:    "\033[2m",
		Error:     "\033[31m",
		DiffAddFg: "\033[38;2;166;227;161m",
		DiffAddBg: "\033[48;2;24;42;28m",
		DiffDelFg: "\033[38;2;243;139;168m",
		DiffDelBg: "\033[48;2;48;24;30m",
		Glamour:   "dark",
	},
	{
		Name:      "warm-mono",
		Base:      tcell.StyleDefault,
		GradFrom:  RGB{245, 228, 196},
		GradTo:    RGB{180, 148, 112},
		Dim:       "\033[38;2;150;142;130m",
		Bold:      "\033[1;38;2;247;242;232m",
		Accent:    "\033[38;2;214;186;148m",
		Border:    "\033[38;2;120;112;100m",
		Error:     "\033[38;2;214;110;106m",
		DiffAddFg: "\033[38;2;190;204;168m",
		DiffAddBg: "\033[48;2;36;38;28m",
		DiffDelFg: "\033[38;2;218;144;132m",
		DiffDelBg: "\033[48;2;44;30;26m",
		Glamour:   "dark",
	},
	{
		Name:      "nord",
		Base:      tcell.StyleDefault,
		GradFrom:  RGB{136, 192, 208},
		GradTo:    RGB{129, 161, 193},
		Dim:       "\033[38;2;120;140;166m",
		Bold:      "\033[1;38;2;229;233;240m",
		Accent:    "\033[38;2;136;192;208m",
		Border:    "\033[38;2;94;129;172m",
		Error:     "\033[38;2;191;97;106m",
		DiffAddFg: "\033[38;2;163;190;140m",
		DiffAddBg: "\033[48;2;36;46;38m",
		DiffDelFg: "\033[38;2;191;97;106m",
		DiffDelBg: "\033[48;2;50;34;38m",
		Glamour:   "dark",
	},
	{
		Name:      "catppuccin",
		Base:      tcell.StyleDefault,
		GradFrom:  RGB{203, 166, 247},
		GradTo:    RGB{137, 180, 250},
		Dim:       "\033[38;2;147;153;178m",
		Bold:      "\033[1;38;2;245;224;220m",
		Accent:    "\033[38;2;137;180;250m",
		Border:    "\033[38;2;116;199;236m",
		Error:     "\033[38;2;243;139;168m",
		DiffAddFg: "\033[38;2;166;227;161m",
		DiffAddBg: "\033[48;2;30;44;38m",
		DiffDelFg: "\033[38;2;243;139;168m",
		DiffDelBg: "\033[48;2;52;28;40m",
		Glamour:   "dark",
	},
	{
		Name:      "ember",
		Base:      tcell.StyleDefault,
		GradFrom:  RGB{250, 179, 135},
		GradTo:    RGB{243, 139, 168},
		Dim:       "\033[38;2;156;134;126m",
		Bold:      "\033[1;38;2;255;236;224m",
		Accent:    "\033[38;2;250;179;135m",
		Border:    "\033[38;2;196;118;108m",
		Error:     "\033[38;2;235;90;110m",
		DiffAddFg: "\033[38;2;198;218;154m",
		DiffAddBg: "\033[48;2;40;40;26m",
		DiffDelFg: "\033[38;2;243;139;168m",
		DiffDelBg: "\033[48;2;54;26;32m",
		Glamour:   "dark",
	},
}

// ThemeByName returns the matching theme, falling back to "default".
func ThemeByName(name string) Theme {
	for _, t := range Themes {
		if t.Name == name {
			return t
		}
	}
	return Themes[0]
}

// ThemeNames returns all registered theme names in order.
func ThemeNames() []string {
	out := make([]string, len(Themes))
	for i, t := range Themes {
		out[i] = t.Name
	}
	return out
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
		t.Bold + "> " + Reset + t.Accent + "ready" + Reset,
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

func init() { RegisterModule(themeModule{}) }
