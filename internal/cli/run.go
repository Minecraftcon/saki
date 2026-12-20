package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"saki/internal/agent"
)

// RunOptions configures non-interactive CLI execution.
type RunOptions struct {
	Agent     *agent.Agent
	SessionID string
	Prompt    string
}

// Run executes a single prompt non-interactively, streaming tool calls, basic
// diffs, command outputs, and assistant text to stdout while persisting the
// session so it can be resumed later in interactive mode.
func Run(ctx context.Context, opts RunOptions) (string, error) {
	sessionID := opts.SessionID
	if sessionID == "" {
		sessionID = fmt.Sprintf("cli-%d", time.Now().Unix())
	}

	pendingArgs := map[string]json.RawMessage{}
	var lastArgs json.RawMessage
	streamedAssistant := false
	compactionOpen := false

	reply, err := opts.Agent.Run(ctx, sessionID, opts.Prompt, func(ev agent.Event) {
		switch ev.Type {
		case "compaction_delta":
			if !compactionOpen {
				fmt.Printf("\n%s%s%s\n", strings.Repeat("-", 20), "compaction", strings.Repeat("-", 27))
				compactionOpen = true
			}
			fmt.Print(ev.Content)

		case "compaction":
			if compactionOpen {
				fmt.Printf("\n%s\n\n", strings.Repeat("-", 57))
				compactionOpen = false
			} else {
				fmt.Printf("\n%s\n\n", agent.CompactionBlockText(ev.Content))
			}

		case "compact_noop":
			fmt.Printf("· %s\n", ev.Content)

		case "reasoning":
			if ev.Content != "" {
				tokens := (len([]rune(ev.Content)) + 3) / 4
				if tokens < 1 {
					tokens = 1
				}
				fmt.Printf("· Thought %d tokens\n", tokens)
			}

		case "tool_call":
			if ev.ToolCall != nil {
				lastArgs = ev.ToolCall.Arguments
				if ev.ToolCall.ID != "" {
					pendingArgs[ev.ToolCall.ID] = ev.ToolCall.Arguments
				}
			}

		case "tool_result":
			if ev.ToolName == "set_session_name" || ev.ToolName == "finish_response" || ev.ToolName == "enter_edit_mode" {
				return
			}
			args := lastArgs
			if ev.ToolCall != nil && ev.ToolCall.ID != "" {
				if a, ok := pendingArgs[ev.ToolCall.ID]; ok {
					args = a
					delete(pendingArgs, ev.ToolCall.ID)
				}
			}
			printToolResult(ev.ToolName, args, ev.ToolResult)

		case "assistant_delta":
			if !streamedAssistant {
				fmt.Println()
				streamedAssistant = true
			}
			fmt.Print(ev.Content)

		case "assistant":
			if streamedAssistant {
				fmt.Println()
				streamedAssistant = false
			} else if ev.Content != "" {
				fmt.Printf("\n%s\n", ev.Content)
			}

		case "retry":
			fmt.Printf("· %s\n", ev.Content)

		case "error":
			fmt.Printf("× error: %s\n", ev.Error)
		}
	})
	if err != nil {
		return sessionID, err
	}
	if streamedAssistant {
		fmt.Println()
	} else if reply != "" && !strings.HasSuffix(reply, "\n") {
		fmt.Printf("\n%s\n", reply)
	}
	fmt.Printf("\n[session: %s — resume with: saki -c %s]\n", sessionID, sessionID)
	return sessionID, nil
}

func printToolResult(name string, args json.RawMessage, result string) {
	target := extractArgTarget(args)
	switch name {
	case "read_file":
		fmt.Printf("Read %s\n", target)
	case "list_dir":
		fmt.Printf("Listed %s\n", target)
	case "grep_search":
		fmt.Printf("Searched %s\n", target)
	case "write_file":
		fmt.Printf("Wrote %s\n", target)
	case "multi_replace_in_file":
		if strings.HasPrefix(result, "error: ") {
			fmt.Printf("× Edit failed %s\n", target)
			return
		}
		fmt.Printf("Edited %s\n", target)
		if _, diff, ok := strings.Cut(result, "\n---diff---\n"); ok && diff != "" {
			for _, line := range strings.Split(diff, "\n") {
				if line == "···" {
					fmt.Println("  ···")
					continue
				}
				if strings.HasPrefix(line, "+ ") || strings.HasPrefix(line, "- ") {
					fmt.Printf("  %s\n", line)
				}
			}
		}
	case "run_command":
		fmt.Printf("Ran %s\n", target)
		body := strings.TrimRight(strings.ReplaceAll(result, "\r\n", "\n"), "\n")
		if body == "" {
			return
		}
		lines := strings.Split(body, "\n")
		const maxLines = 20
		if len(lines) > maxLines {
			fmt.Printf(" └─ … (%d earlier lines)\n", len(lines)-maxLines)
			lines = lines[len(lines)-maxLines:]
		}
		for i, line := range lines {
			if i == 0 {
				fmt.Printf(" └─ %s\n", line)
			} else {
				fmt.Printf("    %s\n", line)
			}
		}
	default:
		if strings.HasPrefix(result, "error: ") {
			fmt.Printf("× %s %s\n", name, target)
		} else {
			fmt.Printf("%s %s\n", name, target)
		}
	}
}

func extractArgTarget(args json.RawMessage) string {
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return ""
	}
	for _, key := range []string{"path", "query", "command", "url"} {
		if v, ok := m[key].(string); ok && v != "" {
			return strings.Join(strings.Fields(v), " ")
		}
	}
	return ""
}
