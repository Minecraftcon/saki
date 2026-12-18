package components

import (
	"encoding/json"
	"fmt"
	"strings"
)

// FormatToolCall returns a compact or verbose line for a tool invocation.
func FormatToolCall(name string, args json.RawMessage, verbose bool) string {
	if name == "set_session_name" || name == "finish_response" {
		return ""
	}
	if verbose {
		return fmt.Sprintf("%s  -> %s(%s)%s\n", Dim, name, string(args), Reset)
	}
	target := extractTarget(name, args)
	switch name {
	case "read_file":
		return fmt.Sprintf("%s  Reading %s%s\n", Dim, target, Reset)
	case "write_file":
		return fmt.Sprintf("%s  Writing %s%s\n", Dim, target, Reset)
	case "list_dir":
		return fmt.Sprintf("%s  Listing %s%s\n", Dim, target, Reset)
	case "run_command":
		return fmt.Sprintf("%s  Running %s%s\n", Dim, target, Reset)
	case "http_request":
		return fmt.Sprintf("%s  Requesting %s%s\n", Dim, target, Reset)
	default:
		return fmt.Sprintf("%s  %s %s%s\n", Dim, name, target, Reset)
	}
}

// FormatToolResult returns a compact or verbose line for a tool result.
func FormatToolResult(name string, args json.RawMessage, result string, verbose bool) string {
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
			return fmt.Sprintf("%s  Inspected %s%s\n", Dim, target, Reset)
		}
		if lr := extractLineRange(args); lr != "" {
			return fmt.Sprintf("%s  Read %s %s%s\n", Dim, target, lr, Reset)
		}
		return fmt.Sprintf("%s  Read %s%s\n", Dim, target, Reset)
	case "write_file":
		return fmt.Sprintf("%s  Wrote %s%s\n", Dim, target, Reset)
	case "list_dir":
		return fmt.Sprintf("%s  Listed %s%s\n", Dim, target, Reset)
	case "run_command":
		return fmt.Sprintf("%s  Ran %s%s\n", Dim, target, Reset)
	default:
		return ""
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

func extractTarget(name string, args json.RawMessage) string {
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return ""
	}
	for _, key := range []string{"path", "command", "url"} {
		if v, ok := m[key].(string); ok && v != "" {
			if len(v) > 48 {
				return v[:48] + "..."
			}
			return v
		}
	}
	return ""
}
