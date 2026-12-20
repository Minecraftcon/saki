package components

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	mutedRed   = "\033[31m"
	mutedGreen = "\033[32m"
)

type toolviewModule struct{}

func (toolviewModule) Name() string { return "toolview" }
func (toolviewModule) Settings() []SettingItem {
	return []SettingItem{
		{Key: "tools.verbose", Label: "Verbose tool calls", Category: "Tools", Kind: SettingBool, Default: false},
	}
}

func init() { RegisterModule(toolviewModule{}) }

// FormatToolCall returns a compact or verbose line for a tool invocation.
func FormatToolCall(name string, args json.RawMessage, verbose bool) string {
	if name == "set_session_name" || name == "finish_response" {
		return ""
	}
	if verbose {
		flatArgs := strings.Join(strings.Fields(string(args)), " ")
		return fmt.Sprintf("%s  -> %s(%s)%s\n", Dim, name, flatArgs, Reset)
	}
	target := extractTarget(name, args)
	switch name {
	case "read_file":
		return fmt.Sprintf("  %s·%s %sReading%s %s%s%s\n", Dim, Reset, Bold, Reset, Dim, target, Reset)
	case "write_file":
		return fmt.Sprintf("  %s·%s %sWriting%s %s%s%s\n", Dim, Reset, Bold, Reset, Dim, target, Reset)
	case "multi_replace_in_file":
		return fmt.Sprintf("  %s·%s %sEditing%s %s%s%s\n", Dim, Reset, Bold, Reset, Dim, target, Reset)
	case "list_dir":
		return fmt.Sprintf("  %s·%s %sListing%s %s%s%s\n", Dim, Reset, Bold, Reset, Dim, target, Reset)
	case "run_command":
		return fmt.Sprintf("  %s·%s %sRunning%s %s%s%s\n", Dim, Reset, Bold, Reset, Dim, target, Reset)
	case "http_request":
		return fmt.Sprintf("  %s·%s %sRequesting%s %s%s%s\n", Dim, Reset, Bold, Reset, Dim, target, Reset)
	default:
		return fmt.Sprintf("  %s·%s %s%s%s %s%s%s\n", Dim, Reset, Bold, name, Reset, Dim, target, Reset)
	}
}

// FormatToolResult returns a compact or verbose line for a tool result.
func FormatToolResult(name string, args json.RawMessage, result string, verbose bool) string {
	return FormatToolResultThemed(name, args, result, verbose, ThemeByName("default"))
}

// FormatToolResultThemed renders a tool result styled with the active theme (including diffs).
func FormatToolResultThemed(name string, args json.RawMessage, result string, verbose bool, t Theme) string {
	return FormatToolResultBlock(name, args, result, verbose, t, 80)
}

// FormatToolResultBlock renders a tool result with block-aligned diffs fitted to width.
func FormatToolResultBlock(name string, args json.RawMessage, result string, verbose bool, t Theme, width int) string {
	if name == "set_session_name" || name == "finish_response" {
		return ""
	}
	if verbose {
		preview := strings.ReplaceAll(result, "\n", " ")
		if len(preview) > 120 {
			preview = preview[:120] + "..."
		}
		return fmt.Sprintf("%s  <- %s%s\n", Dim, preview, Reset)
	}
	target := extractTarget(name, args)
	switch name {
	case "read_file":
		if strings.HasPrefix(result, "non-text file") {
			return fmt.Sprintf("  %s·%s Inspected %s%s%s\n", Dim, Reset, Dim, target, Reset)
		}
		if lr := extractLineRange(args); lr != "" {
			return fmt.Sprintf("  %s·%s Read %s%s%s %s%s%s\n", Dim, Reset, Dim, target, Reset, Dim, lr, Reset)
		}
		n := 1 + strings.Count(result, "\n")
		return fmt.Sprintf("  %s·%s Read %s%s%s %sL1-%d%s\n", Dim, Reset, Dim, target, Reset, Dim, n, Reset)
	case "write_file":
		return fmt.Sprintf("  %s·%s Wrote %s%s%s\n", Dim, Reset, Dim, target, Reset)
	case "multi_replace_in_file":
		if strings.HasPrefix(result, "error: ") {
			return fmt.Sprintf("  %s× Edit failed%s %s%s%s\n", t.Error, Reset, t.Dim, target, Reset)
		}
		// Visible row layout: "  │ " + content = innerW+4 cells. Keep the
		// whole block within the actual terminal width (narrow Termux
		// screens included); a fixed 80-col assumption wraps every padded
		// diff row into a content row + phantom blank row.
		innerW := width - 6
		if innerW < 8 {
			innerW = width - 4
		}
		if innerW < 1 {
			innerW = 1
		}
		var sb strings.Builder
		headerTarget := clampRunes(target, width-14)
		sb.WriteString(fmt.Sprintf("  %s┌─%s Edited %s%s%s\n", t.Dim, Reset, t.Accent, headerTarget, Reset))
		if _, diff, ok := strings.Cut(result, "\n---diff---\n"); ok && diff != "" {
			lines := strings.Split(diff, "\n")
			const maxDiffLines = 20
			omitted := 0
			if !verbose && len(lines) > maxDiffLines {
				omitted = len(lines) - maxDiffLines
				lines = lines[:maxDiffLines]
			}
			for _, line := range lines {
				if line == "···" {
					divider := strings.Repeat("·", innerW)
					sb.WriteString(fmt.Sprintf("  %s│%s %s%s%s\n", t.Dim, Reset, t.Dim, divider, Reset))
					continue
				}
				// ParseANSILine renders a tab as 4 cells and drops \r, so
				// normalize before measuring/truncating/padding --
				// otherwise tabbed (e.g. Go) lines overflow innerW and
				// wrap into a spurious blank continuation row.
				line = strings.ReplaceAll(strings.TrimSuffix(line, "\r"), "\t", "    ")
				rs := []rune(line)
				if len(rs) > innerW {
					line = string(rs[:innerW-1]) + "…"
					rs = []rune(line)
				}
				pad := ""
				if len(rs) < innerW {
					pad = strings.Repeat(" ", innerW-len(rs))
				}
				switch {
				case strings.HasPrefix(line, "- "):
					sb.WriteString(fmt.Sprintf("  %s│%s %s%s%s%s%s\n", t.Dim, Reset, t.DiffDelBg, t.DiffDelFg, line, pad, Reset))
				case strings.HasPrefix(line, "+ "):
					sb.WriteString(fmt.Sprintf("  %s│%s %s%s%s%s%s\n", t.Dim, Reset, t.DiffAddBg, t.DiffAddFg, line, pad, Reset))
				default:
					sb.WriteString(fmt.Sprintf("  %s│%s %s%s%s%s\n", t.Dim, Reset, t.Dim, line, pad, Reset))
				}
			}
			if omitted > 0 {
				sb.WriteString(fmt.Sprintf("  %s│ … (%d more lines)%s\n", t.Dim, omitted, Reset))
			}
		}
		sb.WriteString(fmt.Sprintf("  %s└%s\n", t.Dim, strings.Repeat("─", innerW+1)+Reset))
		return sb.String()
	case "list_dir":
		return fmt.Sprintf("  %s·%s Listed %s%s%s\n", Dim, Reset, Dim, target, Reset)
	case "run_command":
		if strings.Contains(result, "\nerror: ") || strings.HasPrefix(result, "error: ") {
			return fmt.Sprintf("  %s× Failed%s %s%s%s\n", mutedRed, Reset, Dim, target, Reset)
		}
		return fmt.Sprintf("  %s·%s Ran %s%s%s\n", Dim, Reset, Dim, target, Reset)
	case "http_request":
		status := ""
		if first, _, ok := strings.Cut(result, "\n"); ok && strings.HasPrefix(first, "HTTP ") {
			status = " " + first
		}
		if strings.HasPrefix(result, "error: ") {
			return fmt.Sprintf("  %s× Request failed%s %s%s%s\n", mutedRed, Reset, Dim, target, Reset)
		}
		return fmt.Sprintf("  %s·%s Requested %s%s%s%s%s\n", Dim, Reset, Dim, target, Reset, Dim, status+Reset)
	default:
		if strings.HasPrefix(result, "error: ") {
			return fmt.Sprintf("  %s× %s%s %s%s%s\n", mutedRed, name, Reset, Dim, target, Reset)
		}
		if target != "" {
			return fmt.Sprintf("  %s·%s %s %s%s%s\n", Dim, Reset, name, Dim, target, Reset)
		}
		return fmt.Sprintf("  %s·%s %s\n", Dim, Reset, name)
	}
}

func extractLineRange(args json.RawMessage) string {
	var p struct {
		StartLine int `json:"start_line"`
		EndLine   int `json:"end_line"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return ""
	}
	if p.StartLine > 0 && p.EndLine > 0 {
		return fmt.Sprintf("L%d-%d", p.StartLine, p.EndLine)
	}
	if p.StartLine > 0 {
		return fmt.Sprintf("L%d-", p.StartLine)
	}
	if p.EndLine > 0 {
		return fmt.Sprintf("L1-%d", p.EndLine)
	}
	return ""
}

func clampRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	if max <= 1 {
		return "…"
	}
	return string(rs[:max-1]) + "…"
}

func extractTarget(name string, args json.RawMessage) string {
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return ""
	}
	for _, key := range []string{"path", "command", "url"} {
		if v, ok := m[key].(string); ok && v != "" {
			v = strings.Join(strings.Fields(v), " ")
			if len(v) > 72 {
				return v[:72] + "..."
			}
			return v
		}
	}
	return ""
}
