package components

import (
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	cstyles "github.com/alecthomas/chroma/v2/styles"
	"github.com/charmbracelet/glamour"
	gansi "github.com/charmbracelet/glamour/ansi"
	gstyles "github.com/charmbracelet/glamour/styles"
	"github.com/muesli/termenv"
)

var multiBlank = regexp.MustCompile(`\n{3,}`)

type markdownModule struct{}

func (markdownModule) Name() string { return "markdown" }
func (markdownModule) Settings() []SettingItem {
	return []SettingItem{
		{Key: "markdown.enabled", Label: "Markdown rendering", Category: "Appearance", Kind: SettingBool, Default: true},
	}
}

func init() { RegisterModule(markdownModule{}) }

// RenderMarkdown renders markdown to styled ANSI terminal output using glamour.
func RenderMarkdown(md string) string {
	return RenderMarkdownWidth(md, 0)
}

// RenderMarkdownWidth renders markdown wrapped to width (0 = no hard wrap).
func RenderMarkdownWidth(md string, width int) string {
	return RenderMarkdownWidthThemed(md, width, Themes[0])
}

// RenderMarkdownWidthThemed renders markdown wrapped to width using the
// given theme's colors (headings/links in its gradient, body text in its
// accent, quotes/tables in its dim/border colors) on top of the glamour
// base style named by Theme.Glamour ("dark" unless a custom theme says
// otherwise). Code-block syntax highlighting keeps the base style.
// The built-in "default" theme (Glamour "original") is the exception:
// it renders with the untouched original glamour dark style.
// LaTeX segments are pre-rendered to text before glamour sees them.
var (
	glamourMu    sync.Mutex
	glamourCache = map[string]*glamour.TermRenderer{}
)

func cachedGlamourRenderer(width int, t Theme) (*glamour.TermRenderer, error) {
	key := fmt.Sprintf("%s|%d|%s|%v|%v|%v", t.Name, width, t.Glamour, t.ModelTextColor(), t.GradFrom, t.GradTo)
	glamourMu.Lock()
	if r, ok := glamourCache[key]; ok {
		glamourMu.Unlock()
		return r, nil
	}
	glamourMu.Unlock()

	r, err := glamour.NewTermRenderer(
		glamour.WithStyles(glamourStyleForTheme(t)),
		glamour.WithWordWrap(width),
		glamour.WithColorProfile(termenv.TrueColor),
	)
	if err != nil {
		return nil, err
	}
	glamourMu.Lock()
	if len(glamourCache) > 32 {
		glamourCache = map[string]*glamour.TermRenderer{}
	}
	glamourCache[key] = r
	glamourMu.Unlock()
	return r, nil
}

func RenderMarkdownWidthThemed(md string, width int, t Theme) string {
	md = RenderLaTeX(md)
	if width < 0 {
		width = 0
	}
	r, err := cachedGlamourRenderer(width, t)
	if err != nil {
		return md
	}
	out, err := r.Render(md)
	if err != nil {
		return md
	}
	out = multiBlank.ReplaceAllString(out, "\n\n")
	return strings.TrimSpace(out)
}

func hexColor(c RGB) *string {
	s := fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	return &s
}

// glamourStyleForTheme builds a glamour style config for a theme: the
// theme's named glamour base (default dark) with the main elements
// recolored from the theme palette. Backgrounds are left alone except
// where the base style already sets one (inline code), matching the
// themes' "never alters terminal background" rule.
func glamourStyleForTheme(t Theme) gansi.StyleConfig {
	var cfg gansi.StyleConfig
	switch strings.ToLower(strings.TrimSpace(t.Glamour)) {
	case "original":
		// Untouched original glamour dark theming: no palette
		// recoloring, no chroma override. This is what the built-in
		// "default" theme uses for markdown.
		return gstyles.DarkStyleConfig
	case "dracula":
		cfg = gstyles.DraculaStyleConfig
	case "light":
		cfg = gstyles.LightStyleConfig
	case "pink":
		cfg = gstyles.PinkStyleConfig
	case "ascii":
		cfg = gstyles.ASCIIStyleConfig
	case "notty":
		cfg = gstyles.NoTTYStyleConfig
	case "tokyo-night", "tokyonight":
		cfg = gstyles.TokyoNightStyleConfig
	default:
		cfg = gstyles.DarkStyleConfig
	}

	accent := t.AccentRGB
	if accent == (RGB{}) {
		accent = t.GradFrom
	}
	bold := t.BoldRGB
	if bold == (RGB{}) {
		bold = accent
	}
	dim := t.DimRGB
	if dim == (RGB{}) {
		dim = t.GradTo
	}
	border := t.BorderRGB
	if border == (RGB{}) {
		border = dim
	}
	gradFrom := t.GradFrom
	if gradFrom == (RGB{}) {
		gradFrom = accent
	}
	// Model-generated body text has its own color, separate from user
	// text (Theme.UserText*) and from Accent (headings' siblings like
	// inline code still use Accent). Falls back to Accent when unset.
	modelText := t.ModelTextColor()
	if modelText == (RGB{}) {
		modelText = accent
	}

	cfg.Document.Color = hexColor(modelText)
	cfg.Heading.Color = hexColor(gradFrom)
	cfg.H1.Color = hexColor(gradFrom)
	cfg.H1.BackgroundColor = nil
	cfg.H6.Color = hexColor(accent)
	cfg.BlockQuote.Color = hexColor(dim)
	cfg.HorizontalRule.Color = hexColor(border)
	cfg.Link.Color = hexColor(gradFrom)
	cfg.LinkText.Color = hexColor(modelText)
	if t.ErrorRGB != (RGB{}) {
		cfg.Image.Color = hexColor(t.ErrorRGB)
	}
	cfg.ImageText.Color = hexColor(dim)
	if cfg.ImageText.Format == "" {
		cfg.ImageText.Format = "Image: {{.text}} →"
	}
	cfg.Code.Color = hexColor(accent)
	cfg.CodeBlock.Color = hexColor(dim)
	cfg.Table.Color = hexColor(border)
	cfg.DefinitionTerm.Color = hexColor(accent)
	cfg.Strong.Color = hexColor(bold)

	// Syntax highlighting: replace the base style's chroma token colors
	// with the theme's chroma style (hierarchy: Theme.ChromaStyle ->
	// registry by theme name -> default theme's style).
	if cfg.CodeBlock.Chroma != nil {
		cs := resolveChromaStyle(t)
		applyChromaStyle(cfg.CodeBlock.Chroma, cs)
		if bg := cs.Get(chroma.Background).Background; bg.IsSet() {
			cfg.CodeBlock.BackgroundColor = hexColor(RGB{int(bg.Red()), int(bg.Green()), int(bg.Blue())})
		}
	}
	return cfg
}

// resolveChromaStyle picks the chroma style for a theme: the explicit
// ChromaStyle if registered, else a registry style matching the theme
// name, else the default theme's style, else chroma's fallback.
func resolveChromaStyle(t Theme) *chroma.Style {
	if t.ChromaStyle != "" {
		if cs, ok := cstyles.Registry[t.ChromaStyle]; ok {
			return cs
		}
	}
	if cs, ok := cstyles.Registry[t.Name]; ok {
		return cs
	}
	if t.Name != Themes[0].Name && Themes[0].ChromaStyle != "" {
		if cs, ok := cstyles.Registry[Themes[0].ChromaStyle]; ok {
			return cs
		}
	}
	return cstyles.Fallback
}

// applyChromaStyle copies a chroma style's per-token colors/attributes
// into a glamour Chroma config. Glamour's fields mirror chroma token
// types, and Style.Get handles category inheritance, so tokens a
// style doesn't define explicitly still resolve sensibly.
func applyChromaStyle(dst *gansi.Chroma, cs *chroma.Style) {
	if cs == nil {
		return
	}
	prim := func(tt chroma.TokenType) gansi.StylePrimitive {
		e := cs.Get(tt)
		p := gansi.StylePrimitive{}
		if e.Colour.IsSet() {
			p.Color = hexColor(RGB{int(e.Colour.Red()), int(e.Colour.Green()), int(e.Colour.Blue())})
		}
		if e.Background.IsSet() {
			p.BackgroundColor = hexColor(RGB{int(e.Background.Red()), int(e.Background.Green()), int(e.Background.Blue())})
		}
		if e.Bold == chroma.Yes {
			b := true
			p.Bold = &b
		}
		if e.Italic == chroma.Yes {
			b := true
			p.Italic = &b
		}
		if e.Underline == chroma.Yes {
			b := true
			p.Underline = &b
		}
		return p
	}
	dst.Text = prim(chroma.Text)
	dst.Error = prim(chroma.Error)
	dst.Comment = prim(chroma.Comment)
	dst.CommentPreproc = prim(chroma.CommentPreproc)
	dst.Keyword = prim(chroma.Keyword)
	dst.KeywordReserved = prim(chroma.KeywordReserved)
	dst.KeywordNamespace = prim(chroma.KeywordNamespace)
	dst.KeywordType = prim(chroma.KeywordType)
	dst.Operator = prim(chroma.Operator)
	dst.Punctuation = prim(chroma.Punctuation)
	dst.Name = prim(chroma.Name)
	dst.NameBuiltin = prim(chroma.NameBuiltin)
	dst.NameTag = prim(chroma.NameTag)
	dst.NameAttribute = prim(chroma.NameAttribute)
	dst.NameClass = prim(chroma.NameClass)
	dst.NameConstant = prim(chroma.NameConstant)
	dst.NameDecorator = prim(chroma.NameDecorator)
	dst.NameException = prim(chroma.NameException)
	dst.NameFunction = prim(chroma.NameFunction)
	dst.NameOther = prim(chroma.NameOther)
	dst.Literal = prim(chroma.Literal)
	dst.LiteralNumber = prim(chroma.LiteralNumber)
	dst.LiteralDate = prim(chroma.LiteralDate)
	dst.LiteralString = prim(chroma.LiteralString)
	dst.LiteralStringEscape = prim(chroma.LiteralStringEscape)
	dst.GenericDeleted = prim(chroma.GenericDeleted)
	dst.GenericEmph = prim(chroma.GenericEmph)
	dst.GenericInserted = prim(chroma.GenericInserted)
	dst.GenericStrong = prim(chroma.GenericStrong)
	dst.GenericSubheading = prim(chroma.GenericSubheading)
	dst.Background = prim(chroma.Background)
}

// MarkdownStream buffers deltas and renders completed lines with glamour while streaming.
type MarkdownStream struct {
	buf     strings.Builder
	inFence bool
	lines   int
}

// NewMarkdownStream creates a new MarkdownStream.
func NewMarkdownStream() *MarkdownStream {
	return &MarkdownStream{}
}

// Write appends a delta and returns any newly completed rendered lines.
func (s *MarkdownStream) Write(delta string) string {
	s.buf.WriteString(delta)
	var out strings.Builder
	for {
		str := s.buf.String()
		idx := strings.IndexByte(str, '\n')
		if idx < 0 {
			break
		}
		line := str[:idx]
		s.buf.Reset()
		s.buf.WriteString(str[idx+1:])

		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			s.inFence = !s.inFence
		}
		if s.inFence || strings.HasPrefix(trimmed, "```") {
			out.WriteString(line)
			out.WriteByte('\n')
			s.lines++
		} else if trimmed == "" {
			out.WriteByte('\n')
			s.lines++
		} else {
			rendered := RenderMarkdown(line)
			out.WriteString(rendered)
			out.WriteByte('\n')
			s.lines += 1 + strings.Count(rendered, "\n")
		}
	}
	return out.String()
}

// Lines returns the number of terminal lines emitted so far.
func (s *MarkdownStream) Lines() int {
	return s.lines
}
