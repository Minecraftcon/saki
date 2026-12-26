package agent

import (
	"encoding/json"
	"fmt"
	"strings"
)

type toolRepeatGuard struct {
	counts map[string]int
}

func newToolRepeatGuard() *toolRepeatGuard {
	return &toolRepeatGuard{counts: make(map[string]int)}
}

// Check records the tool call and returns an optional nudge/warning suffix
// if the same or very similar call is being repeated without an intervening edit.
func (g *toolRepeatGuard) Check(name string, args json.RawMessage) string {
	switch name {
	case "write_file", "replace_in_file", "multi_replace_in_file":
		var p struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(args, &p) == nil && p.Path != "" {
			prefix := "read_file:" + p.Path + ":"
			for k := range g.counts {
				if strings.HasPrefix(k, prefix) {
					delete(g.counts, k)
				}
			}
		}
		return ""
	}

	key := toolCallKey(name, args)
	if key == "" {
		return ""
	}
	g.counts[key]++
	n := g.counts[key]
	if n == 2 {
		return fmt.Sprintf("\n\n<system type=\"notice\">You already ran a similar %s call earlier. Reuse the previous result or narrow your query instead of repeating it.</system>", name)
	}
	if n >= 3 {
		return fmt.Sprintf("\n\n<system type=\"warning\">Repeated %s call (#%d). Stop repeating this call; use grep_search, narrow start_line/end_line, or proceed with your response.</system>", name, n)
	}
	return ""
}

func toolCallKey(name string, args json.RawMessage) string {
	switch name {
	case "read_file":
		var p struct {
			Path      string `json:"path"`
			StartLine int    `json:"start_line"`
			EndLine   int    `json:"end_line"`
		}
		if json.Unmarshal(args, &p) != nil || p.Path == "" {
			return ""
		}
		return fmt.Sprintf("read_file:%s:%d:%d", p.Path, p.StartLine, p.EndLine)
	case "list_dir":
		var p struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(args, &p)
		return "list_dir:" + strings.TrimSpace(p.Path)
	case "grep_search":
		var p struct {
			Query string `json:"query"`
			Path  string `json:"path"`
		}
		if json.Unmarshal(args, &p) != nil || p.Query == "" {
			return ""
		}
		return "grep_search:" + p.Query + ":" + p.Path
	case "run_command":
		var p struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(args, &p) != nil || p.Command == "" {
			return ""
		}
		return "run_command:" + strings.Join(strings.Fields(p.Command), " ")
	default:
		return ""
	}
}
