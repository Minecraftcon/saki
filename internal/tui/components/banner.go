package components

import (
	"regexp"
	"strings"
)

var sakiBanner = []string{
	"███████  █████  ██   ██ ██",
	"██      ██   ██ ██  ██  ██",
	"███████ ███████ █████   ██",
	"     ██ ██   ██ ██  ██  ██",
	"███████ ██   ██ ██   ██ ██",
}

const bannerWidth = 26

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func visibleLen(s string) int {
	return len([]rune(ansiRe.ReplaceAllString(s, "")))
}

// RenderBanner returns a responsive startup header styled with the active theme:
// - Wide (fits banner + gap + longest info line): ASCII banner with info lines beside it.
// - Medium (>= 28 cols): ASCII banner stacked above info lines.
// - Small (< 28 cols): compact gradient "saki" text above info lines.
func RenderBanner(t Theme, width int, info []string) string {
	var sb strings.Builder

	maxInfo := 0
	for _, line := range info {
		if n := visibleLen(line); n > maxInfo {
			maxInfo = n
		}
	}

	if width >= bannerWidth+3+maxInfo {
		for i, line := range sakiBanner {
			sb.WriteString(t.Gradient(line))
			if i < len(info) && info[i] != "" {
				sb.WriteString("   ")
				sb.WriteString(info[i])
			}
			sb.WriteByte('\n')
		}
		for i := len(sakiBanner); i < len(info); i++ {
			sb.WriteString(strings.Repeat(" ", bannerWidth+3))
			sb.WriteString(info[i])
			sb.WriteByte('\n')
		}
		sb.WriteByte('\n')
		return sb.String()
	}

	if width >= bannerWidth+2 {
		for _, line := range sakiBanner {
			sb.WriteString(t.Gradient(line))
			sb.WriteByte('\n')
		}
	} else {
		sb.WriteString(t.Gradient("saki"))
		sb.WriteByte('\n')
	}

	for _, line := range info {
		if line != "" {
			sb.WriteString(line)
			sb.WriteByte('\n')
		}
	}
	sb.WriteByte('\n')
	return sb.String()
}
