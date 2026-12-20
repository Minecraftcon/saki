package components

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/glamour"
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
	md = RenderLaTeX(md)
	if width < 0 {
		width = 0
	}
	r, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle("dark"),
		glamour.WithWordWrap(width),
	)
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
