package components

import (
	"reflect"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
	cstyles "github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/glamour"
	gstyles "github.com/charmbracelet/glamour/styles"
	"github.com/muesli/termenv"
)

// Markdown must follow the active theme: headings/body/links are
// recolored from the theme palette instead of glamour's fixed "dark".
func TestMarkdownThemedColors(t *testing.T) {
	md := "# Title\n\nHello **world** and [a link](http://x.test).\n\n- one\n- two\n"
	nord := RenderMarkdownWidthThemed(md, 60, ThemeByName("nord"))
	// nord GradFrom #88c0d0 heading/link color, Accent #88c0d0 body,
	// Bold #e5e9f0 strong color -- as 24-bit SGR sequences.
	for _, seq := range []string{"38;2;136;192;208", "38;2;229;233;240"} {
		if !strings.Contains(nord, seq) {
			t.Errorf("nord markdown missing %q in:\n%q", seq, nord)
		}
	}
	def := RenderMarkdownWidthThemed(md, 60, ThemeByName("default"))
	if strings.Contains(def, "38;2;136;192;208") {
		t.Error("default-themed markdown unexpectedly contains nord accent color")
	}
	// Default is the original glamour dark theming (see
	// TestDefaultThemeIsOriginalGlamour), not the default palette:
	// its grey accent must not be forced onto markdown.
	if strings.Contains(def, "38;2;220;220;220") {
		t.Errorf("default markdown should be original glamour, not recolored with palette accent in:\n%q", def)
	}
	// Content survives rendering.
	for _, want := range []string{"Title", "world", "one"} {
		if !strings.Contains(nord, want) {
			t.Errorf("nord markdown missing %q", want)
		}
	}
}

// The built-in "default" theme must render markdown with the original,
// untouched glamour dark theming (no palette recoloring, no chroma
// override), while its UI colors remain the default grey palette.
func TestDefaultThemeIsOriginalGlamour(t *testing.T) {
	th := ThemeByName("default")
	if th.Glamour != "original" {
		t.Fatalf("default theme Glamour = %q, want %q", th.Glamour, "original")
	}
	cfg := glamourStyleForTheme(th)
	if !reflect.DeepEqual(cfg, gstyles.DarkStyleConfig) {
		t.Fatalf("default glamour style is not the untouched original dark config:\n got %+v\nwant %+v", cfg, gstyles.DarkStyleConfig)
	}

	md := "# Title\n\nHello **world** and [a link](http://x.test).\n\n```go\npackage main\n```\n"
	// Rendered output must match a direct glamour render with the
	// original dark style at the same wrap/profile.
	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(gstyles.DarkStyleConfig),
		glamour.WithWordWrap(60),
		glamour.WithColorProfile(termenv.TrueColor),
	)
	if err != nil {
		t.Fatal(err)
	}
	want, err := r.Render(md)
	if err != nil {
		t.Fatal(err)
	}
	want = strings.TrimSpace(multiBlank.ReplaceAllString(want, "\n\n"))
	if got := RenderMarkdownWidthThemed(md, 60, th); got != want {
		t.Errorf("default markdown render != original glamour dark render:\n got:\n%q\nwant:\n%q", got, want)
	}
}

func TestGlamourStyleBaseByName(t *testing.T) {
	// H1.Prefix is not overridden by theme recoloring, so it identifies
	// which glamour base config was selected: dark prefixes H1 with a
	// space, dracula with "# ". Unknown/empty names fall back to dark.
	for name, wantPrefix := range map[string]string{
		"":              " ",
		"dark":          " ",
		"unknown-style": " ",
		"dracula":       "# ",
	} {
		th := ThemeByName("default")
		th.Glamour = name
		cfg := glamourStyleForTheme(th)
		if cfg.H1.Prefix != wantPrefix {
			t.Errorf("Glamour=%q H1.Prefix = %q, want %q", name, cfg.H1.Prefix, wantPrefix)
		}
	}
}

// Syntax highlighting hierarchy: Theme.ChromaStyle -> chroma registry
// by theme name -> default theme's style. The resulting glamour chroma
// colors must come from the resolved chroma style, not the glamour base.
func TestChromaStyleHierarchy(t *testing.T) {
	// Explicit ChromaStyle wins.
	th := ThemeByName("nord")
	cfg := glamourStyleForTheme(th)
	want := cstyles.Get("nord").Get(chroma.Comment).Colour.String()
	if cfg.CodeBlock.Chroma == nil || cfg.CodeBlock.Chroma.Comment.Color == nil || *cfg.CodeBlock.Chroma.Comment.Color != want {
		t.Errorf("nord comment color = %v, want chroma nord comment %q", cfg.CodeBlock.Chroma.Comment.Color, want)
	}

	// No ChromaStyle: resolve by theme name in the registry.
	th2 := Theme{Name: "dracula", GradFrom: RGB{1, 2, 3}, AccentRGB: RGB{4, 5, 6}}
	cfg2 := glamourStyleForTheme(th2)
	want2 := cstyles.Get("dracula").Get(chroma.Keyword).Colour.String()
	if cfg2.CodeBlock.Chroma.Keyword.Color == nil || *cfg2.CodeBlock.Chroma.Keyword.Color != want2 {
		t.Errorf("by-name dracula keyword = %v, want %q", cfg2.CodeBlock.Chroma.Keyword.Color, want2)
	}

	// Unknown name and no ChromaStyle: default theme's style.
	th3 := Theme{Name: "no-such-theme", GradFrom: RGB{1, 2, 3}, AccentRGB: RGB{4, 5, 6}}
	cfg3 := glamourStyleForTheme(th3)
	want3 := cstyles.Get(Themes[0].ChromaStyle).Get(chroma.Keyword).Colour.String()
	if cfg3.CodeBlock.Chroma.Keyword.Color == nil || *cfg3.CodeBlock.Chroma.Keyword.Color != want3 {
		t.Errorf("fallback keyword = %v, want default theme chroma %q", cfg3.CodeBlock.Chroma.Keyword.Color, want3)
	}
}

// Fenced code renders with syntax highlighting (ANSI color) under a theme.
func TestMarkdownFencedCodeHighlighted(t *testing.T) {
	md := "```go\npackage main\n\n// comment\nfunc main() { println(\"hi\") }\n```\n"
	out := RenderMarkdownWidthThemed(md, 60, ThemeByName("nord"))
	if !strings.Contains(out, "package") {
		t.Errorf("rendered code missing source text:\n%q", out)
	}
	if !strings.Contains(out, "\x1b[38;2;") {
		t.Errorf("rendered code has no truecolor sequences:\n%q", out)
	}
}
