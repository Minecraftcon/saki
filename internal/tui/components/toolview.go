package components

import (
	"encoding/json"
	"fmt"
	"strings"
)

type toolviewModule struct{}

func (toolviewModule) Name() string { return "toolview" }
func (toolviewModule) Settings() []SettingItem {
	return []SettingItem{
		{Key: "tools.verbosity", Label: "Toolcall verbosity", Category: "Tools", Kind: SettingSelect, Options: []string{"Exact", "Verbose", "Simplified"}, Default: "Exact"},
	}
}

func init() { RegisterModule(toolviewModule{}) }

// MaxDiffLines caps collapsed (non-verbose, non-expanded) diff previews.
// Set from the tools.max_diff_lines setting via SetMaxDiffLines.
var MaxDiffLines = 20

// SetMaxDiffLines updates the collapsed-diff line cap (min 1).
func SetMaxDiffLines(n int) {
	if n < 1 {
		n = 1
	}
	MaxDiffLines = n
}

// FormatToolCall returns a compact or verbose line for a tool invocation.
func FormatToolCall(name string, args json.RawMessage, verbose bool) string {
	if name == "set_session_name" || name == "finish_response" || name == "enter_edit_mode" {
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
	case "grep_search":
		return fmt.Sprintf("  %s·%s %sSearching%s %s%s%s\n", Dim, Reset, Bold, Reset, Dim, target, Reset)
	case "manage_task":
		return fmt.Sprintf("  %s·%s %sTask%s %s%s%s\n", Dim, Reset, Bold, Reset, Dim, target, Reset)
	case "run_command":
		return fmt.Sprintf("  %s·%s %sRunning%s %s%s%s\n", Dim, Reset, Bold, Reset, Dim, target, Reset)
	case "http_request":
		return fmt.Sprintf("  %s·%s %sRequesting%s %s%s%s\n", Dim, Reset, Bold, Reset, Dim, target, Reset)
	case "web":
		verb, _, wTarget := webActionLabel(args)
		return fmt.Sprintf("  %s·%s %s%s%s %s%s%s\n", Dim, Reset, Bold, verb, Reset, Dim, wTarget, Reset)
	default:
		return fmt.Sprintf("  %s·%s %s%s%s %s%s%s\n", Dim, Reset, Bold, name, Reset, Dim, target, Reset)
	}
}

// ToolStatusLabel returns the in-progress label for a running tool,
// e.g. "Running make test". Shown on the spinner row while the tool
// executes -- without it the row sits on "Preparing toolcalls (N)" for
// the whole execution, which reads as hung for long commands.
func ToolStatusLabel(name string, args json.RawMessage) string {
	if name == "set_session_name" || name == "finish_response" {
		return ""
	}
	verb := name
	switch name {
	case "read_file":
		verb = "Reading"
	case "write_file":
		verb = "Writing"
	case "multi_replace_in_file":
		verb = "Editing"
	case "list_dir":
		verb = "Listing"
	case "run_command":
		verb = "Running"
	case "http_request":
		verb = "Requesting"
	case "web":
		wVerb, _, wTarget := webActionLabel(args)
		wTarget = clampRunes(wTarget, 48)
		if wTarget == "" {
			return wVerb
		}
		return wVerb + " " + wTarget
	}
	target := clampRunes(extractTarget(name, args), 48)
	if target == "" {
		return verb
	}
	return verb + " " + target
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
	return FormatToolResultView(name, args, result, verbose, false, t, width)
}

// FormatToolResultView renders a tool result in compact, expanded (Ctrl+O), or verbose (-v) mode.
func FormatToolResultView(name string, args json.RawMessage, result string, verbose, expanded bool, t Theme, width int) string {
	if name == "set_session_name" || name == "finish_response" || name == "enter_edit_mode" {
		return ""
	}
	if verbose {
		limit := 120
		if width-5 < limit {
			limit = width - 5
		}
		preview := clampRunes(strings.ReplaceAll(result, "\n", " "), limit)
		return fmt.Sprintf("%s  <- %s%s\n", t.Dim, preview, Reset)
	}
	target := extractTarget(name, args)
	// One-line previews must fit the actual terminal width; the fixed
	// 72-rune extractTarget cap alone overflows narrow screens (e.g.
	// Termux) and hard-wraps mid-token. Budget leaves room for the
	// longest verb prefixes ("  · Requesting ", "  × Search failed ").
	if w := width - 16; w > 0 {
		target = clampRunes(target, w)
	} else {
		target = ""
	}
	switch name {
	case "read_file":
		if strings.HasPrefix(result, "non-text file") {
			return fmt.Sprintf("  %s·%s Inspected %s%s%s\n", t.Dim, Reset, t.Dim, target, Reset)
		}
		if lr := extractLineRange(args); lr != "" {
			return fmt.Sprintf("  %s·%s Read %s%s%s %s%s%s\n", t.Dim, Reset, t.Dim, target, Reset, t.Dim, lr, Reset)
		}
		n := 1 + strings.Count(result, "\n")
		return fmt.Sprintf("  %s·%s Read %s%s%s %sL1-%d%s\n", t.Dim, Reset, t.Dim, target, Reset, t.Dim, n, Reset)
	case "write_file":
		return fmt.Sprintf("  %s·%s Wrote %s%s%s\n", t.Dim, Reset, t.Dim, target, Reset)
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
		headerTarget := clampRunes(target, width-14)
		if t.IsBlocky("diff") {
			diffBg := t.BlockBgANSIFor("diff")
			blockInner := BlockInnerWidth(width)
			var bsb strings.Builder
			bsb.WriteString(RenderBlockyLineWithBg(t, width, t.Accent, diffBg, ""))
			bsb.WriteString(RenderBlockyLineWithBg(t, width, t.Accent, diffBg, fmt.Sprintf("%sEdited%s %s", t.Bold, Reset, headerTarget)))
			if _, diff, ok := strings.Cut(result, "\n---diff---\n"); ok && diff != "" {
				lines := strings.Split(diff, "\n")
				maxDiffLines := MaxDiffLines
				omitted := 0
				if !verbose && !expanded && len(lines) > maxDiffLines {
					omitted = len(lines) - maxDiffLines
					lines = lines[:maxDiffLines]
				}
				for _, line := range lines {
					if line == "···" {
						divider := strings.Repeat("·", blockInner)
						bsb.WriteString(RenderBlockyLineWithBg(t, width, t.Border, diffBg, t.Dim+divider+Reset))
						continue
					}
					line = strings.ReplaceAll(strings.ReplaceAll(line, "\r", ""), "\t", "    ")
					switch {
					case strings.HasPrefix(line, "- "):
						bsb.WriteString(RenderBlockyLineWithBg(t, width, t.Error, t.DiffDelBg, t.DiffDelFg+line+Reset))
					case strings.HasPrefix(line, "+ "):
						bsb.WriteString(RenderBlockyLineWithBg(t, width, t.Accent, t.DiffAddBg, t.DiffAddFg+line+Reset))
					default:
						bsb.WriteString(RenderBlockyLineWithBg(t, width, t.Border, diffBg, t.Dim+line+Reset))
					}
				}
				if omitted > 0 {
					bsb.WriteString(RenderBlockyLineWithBg(t, width, t.Border, diffBg, fmt.Sprintf("%s… (%d more lines)%s", t.Dim, omitted, Reset)))
				}
			}
			bsb.WriteString(RenderBlockyLineWithBg(t, width, t.Accent, diffBg, ""))
			return bsb.String() + "\n"
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("  %s┌─%s Edited %s%s%s\n", t.Dim, Reset, t.Accent, headerTarget, Reset))
		if _, diff, ok := strings.Cut(result, "\n---diff---\n"); ok && diff != "" {
			lines := strings.Split(diff, "\n")
			maxDiffLines := MaxDiffLines
			omitted := 0
			if !verbose && !expanded && len(lines) > maxDiffLines {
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
				line = strings.ReplaceAll(strings.ReplaceAll(line, "\r", ""), "\t", "    ")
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
		return fmt.Sprintf("  %s·%s Listed %s%s%s\n", t.Dim, Reset, t.Dim, target, Reset)
	case "grep_search":
		if strings.HasPrefix(result, "error: ") {
			return fmt.Sprintf("  %s× Search failed%s %s%s%s\n", t.Error, Reset, t.Dim, target, Reset)
		}
		return fmt.Sprintf("  %s·%s Searched %s%s%s\n", t.Dim, Reset, t.Dim, target, Reset)
	case "manage_task":
		if strings.HasPrefix(result, "error: ") {
			return fmt.Sprintf("  %s× Task failed%s %s%s%s\n", t.Error, Reset, t.Dim, target, Reset)
		}
		var mp struct {
			Action string `json:"action"`
			TaskID string `json:"task_id"`
		}
		_ = json.Unmarshal(args, &mp)
		switch mp.Action {
		case "status":
			return fmt.Sprintf("  %s·%s Checked %s%s%s\n", t.Dim, Reset, t.Dim, mp.TaskID, Reset)
		case "kill":
			return fmt.Sprintf("  %s·%s Killed %s%s%s\n", t.Dim, Reset, t.Dim, mp.TaskID, Reset)
		case "send_input":
			return fmt.Sprintf("  %s·%s Sent input to %s%s%s\n", t.Dim, Reset, t.Dim, mp.TaskID, Reset)
		case "list":
			return fmt.Sprintf("  %s·%s Listed tasks\n", t.Dim, Reset)
		default:
			return fmt.Sprintf("  %s·%s Task %s%s%s\n", t.Dim, Reset, t.Dim, target, Reset)
		}
	case "run_command":
		bgNote := ""
		if strings.Contains(result, `"status": "backgrounded"`) {
			var bg struct {
				TaskID string `json:"task_id"`
				Output string `json:"output"`
			}
			if json.Unmarshal([]byte(result), &bg) == nil && bg.TaskID != "" {
				bgNote = fmt.Sprintf("  %s·%s Timeout for task %s%s%s was reached\n", t.Dim, Reset, t.Accent, bg.TaskID, Reset)
				result = bg.Output
			}
		}
		failed := strings.Contains(result, "\nerror: ") || strings.HasPrefix(result, "error: ")
		if !expanded {
			if failed {
				return fmt.Sprintf("  %s× Failed%s %s%s%s\n", t.Error, Reset, t.Dim, target, Reset) + bgNote
			}
			return fmt.Sprintf("  %s·%s Ran %s%s%s\n", t.Dim, Reset, t.Dim, target, Reset) + bgNote
		}
		innerW := width - 6
		if innerW < 24 {
			innerW = 24
		}
		// Expanded view shows the FULL command (wrapped below), not the
		// 72-rune collapsed preview from extractTarget.
		fullCmd := ""
		var cmdArgs struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(args, &cmdArgs) == nil {
			fullCmd = strings.ReplaceAll(cmdArgs.Command, "\033", "")
		}
		if t.IsBlocky("command") {
			bar := t.Accent
			if failed {
				bar = t.Error
			}
			blockInner := BlockInnerWidth(width)
			var blockLines []string
			label := "Ran"
			if failed {
				label = "Failed"
			}
			if fullCmd != "" {
				wrappedCmd := WrapRunes("$ "+fullCmd, blockInner)
				for _, cl := range wrappedCmd {
					blockLines = append(blockLines, fmt.Sprintf("%s%s%s", t.Bold, cl, Reset))
				}
			} else {
				blockLines = append(blockLines, fmt.Sprintf("%s%s%s %s", t.Bold, label, Reset, target))
			}
			blockLines = append(blockLines, "")
			body := strings.TrimRight(result, "\n")
			if body == "" {
				blockLines = append(blockLines, t.Dim+"(empty)"+Reset)
			} else {
				lines := strings.Split(body, "\n")
				const maxCmdLines = 20
				if len(lines) > maxCmdLines {
					omitted := len(lines) - maxCmdLines
					blockLines = append(blockLines, fmt.Sprintf("%s… (%d earlier lines)%s", t.Dim, omitted, Reset))
					lines = lines[len(lines)-maxCmdLines:]
				}
				for _, line := range lines {
					line = strings.ReplaceAll(strings.ReplaceAll(line, "\t", "    "), "\r", "")
					blockLines = append(blockLines, WrapANSI(line, blockInner)...)
				}
			}
			return RenderBlockyBlock(t, width, bar, "command", blockLines) + bgNote + "\n"
		}
		var sb strings.Builder
		if failed {
			if fullCmd != "" {
				sb.WriteString(fmt.Sprintf("  %s┌─%s %sFailed%s\n", t.Dim, Reset, t.Error, Reset))
			} else {
				headerTarget := clampRunes(target, innerW-7)
				sb.WriteString(fmt.Sprintf("  %s┌─%s %sFailed%s %s%s%s\n", t.Dim, Reset, t.Error, Reset, t.Dim, headerTarget, Reset))
			}
		} else if fullCmd != "" {
			sb.WriteString(fmt.Sprintf("  %s┌─%s Ran\n", t.Dim, Reset))
		} else {
			headerTarget := clampRunes(target, innerW-7)
			sb.WriteString(fmt.Sprintf("  %s┌─%s Ran %s%s%s\n", t.Dim, Reset, t.Accent, headerTarget, Reset))
		}
		if fullCmd != "" {
			writeWrappedCommand(&sb, fullCmd, innerW, t)
		}
		body := strings.TrimRight(result, "\n")
		if body == "" {
			sb.WriteString(fmt.Sprintf("  %s│%s %s(empty)%s\n", t.Dim, Reset, t.Dim, Reset))
		} else {
			lines := strings.Split(body, "\n")
			const maxCmdLines = 20
			if len(lines) > maxCmdLines {
				omitted := len(lines) - maxCmdLines
				sb.WriteString(fmt.Sprintf("  %s│%s %s… (%d earlier lines)%s\n", t.Dim, Reset, t.Dim, omitted, Reset))
				lines = lines[len(lines)-maxCmdLines:]
			}
			for _, line := range lines {
				line = strings.ReplaceAll(line, "\t", "    ")
				line = strings.ReplaceAll(line, "\r", "")
				clamped := ClampANSI(line, innerW)
				if strings.Contains(clamped, "\033[") {
					sb.WriteString(fmt.Sprintf("  %s│%s %s%s\n", t.Dim, Reset, clamped, Reset))
				} else {
					sb.WriteString(fmt.Sprintf("  %s│%s %s\n", t.Dim, Reset, clamped))
				}
			}
		}
		sb.WriteString(fmt.Sprintf("  %s└%s\n", t.Dim, strings.Repeat("─", innerW+1)+Reset))
		return sb.String() + bgNote
	case "http_request":
		status := ""
		if first, _, ok := strings.Cut(result, "\n"); ok && strings.HasPrefix(first, "HTTP ") {
			status = " " + first
		}
		if strings.HasPrefix(result, "error: ") {
			return fmt.Sprintf("  %s× Request failed%s %s%s%s\n", t.Error, Reset, t.Dim, target, Reset)
		}
		return fmt.Sprintf("  %s·%s Requested %s%s%s%s%s\n", t.Dim, Reset, t.Dim, target, Reset, t.Dim, status+Reset)
	case "web":
		_, past, wTarget := webActionLabel(args)
		if w := width - 16; w > 0 {
			wTarget = clampRunes(wTarget, w)
		} else {
			wTarget = ""
		}
		if strings.HasPrefix(result, "error: ") {
			return fmt.Sprintf("  %s× %s failed%s %s%s%s\n", t.Error, past, Reset, t.Dim, wTarget, Reset)
		}
		if wTarget != "" {
			return fmt.Sprintf("  %s·%s %s %s%s%s\n", t.Dim, Reset, past, t.Dim, wTarget, Reset)
		}
		return fmt.Sprintf("  %s·%s %s\n", t.Dim, Reset, past)
	default:
		if strings.HasPrefix(result, "error: ") {
			return fmt.Sprintf("  %s× %s%s %s%s%s\n", t.Error, name, Reset, t.Dim, target, Reset)
		}
		if target != "" {
			return fmt.Sprintf("  %s·%s %s %s%s%s\n", t.Dim, Reset, name, t.Dim, target, Reset)
		}
		return fmt.Sprintf("  %s·%s %s\n", t.Dim, Reset, name)
	}
}

// writeWrappedCommand renders a full command inside an expanded
// run_command box: original newlines preserved, long lines wrapped
// (never elided) at the box width, first line prefixed with "$".
func writeWrappedCommand(sb *strings.Builder, cmd string, innerW int, t Theme) {
	budget := innerW - 2
	if budget < 8 {
		budget = 8
	}
	first := true
	for _, line := range strings.Split(cmd, "\n") {
		line = strings.ReplaceAll(strings.ReplaceAll(line, "\r", ""), "\t", "    ")
		rs := []rune(line)
		if len(rs) == 0 {
			sb.WriteString(fmt.Sprintf("  %s│%s\n", t.Dim, Reset))
			continue
		}
		for len(rs) > 0 {
			n := budget
			if len(rs) < n {
				n = len(rs)
			}
			chunk := string(rs[:n])
			rs = rs[n:]
			if first {
				sb.WriteString(fmt.Sprintf("  %s│%s %s$%s %s\n", t.Dim, Reset, t.Dim, Reset, chunk))
				first = false
			} else {
				sb.WriteString(fmt.Sprintf("  %s│%s   %s\n", t.Dim, Reset, chunk))
			}
		}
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

// ClampANSI truncates s to at most max visible runes without counting or
// slicing inside ANSI CSI escape sequences (\033[...m).
func ClampANSI(s string, max int) string {
	if max <= 0 {
		return s
	}
	rs := []rune(s)
	var out strings.Builder
	visible := 0
	hasANSI := false
	truncated := false
	for i := 0; i < len(rs); i++ {
		if rs[i] == '\033' && i+1 < len(rs) && rs[i+1] == '[' {
			j := i + 2
			for j < len(rs) && !((rs[j] >= 'A' && rs[j] <= 'Z') || (rs[j] >= 'a' && rs[j] <= 'z')) {
				j++
			}
			if j < len(rs) {
				hasANSI = true
				out.WriteString(string(rs[i : j+1]))
				i = j
				continue
			}
		}
		if visible >= max-1 {
			// Check if there is any remaining visible rune.
			remVisible := false
			for k := i; k < len(rs); k++ {
				if rs[k] == '\033' && k+1 < len(rs) && rs[k+1] == '[' {
					j := k + 2
					for j < len(rs) && !((rs[j] >= 'A' && rs[j] <= 'Z') || (rs[j] >= 'a' && rs[j] <= 'z')) {
						j++
					}
					if j < len(rs) {
						k = j
						continue
					}
				}
				remVisible = true
				break
			}
			if remVisible && visible >= max-1 {
				if max == 1 {
					out.Reset()
				}
				out.WriteRune('…')
				truncated = true
				break
			}
		}
		out.WriteRune(rs[i])
		visible++
	}
	if truncated && hasANSI {
		out.WriteString(Reset)
	}
	return out.String()
}

func webActionLabel(args json.RawMessage) (present, past, target string) {
	var p struct {
		Action string `json:"action"`
		Query  string `json:"query"`
		URL    string `json:"url"`
	}
	_ = json.Unmarshal(args, &p)
	clean := func(s string) string {
		s = strings.Join(strings.Fields(s), " ")
		if len(s) > 72 {
			return s[:72] + "..."
		}
		return s
	}
	switch strings.ToLower(strings.TrimSpace(p.Action)) {
	case "search":
		return "Searching", "Searched", clean(p.Query)
	case "fetch":
		return "Reading page", "Read page", clean(p.URL)
	default:
		if p.Query != "" {
			return "Searching", "Searched", clean(p.Query)
		}
		if p.URL != "" {
			return "Reading page", "Read page", clean(p.URL)
		}
		return "Web", "Web", extractTarget("web", args)
	}
}

func extractTarget(name string, args json.RawMessage) string {
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return ""
	}
	for _, key := range []string{"path", "query", "task_id", "action", "command", "url"} {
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
