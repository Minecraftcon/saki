package agent

import (
	"encoding/json"

	"saki/internal/llm"
)

// Mode represents the agent's current execution phase for a user prompt.
type Mode string

const (
	ModeInspect Mode = "inspect"
	ModeEdit    Mode = "edit"
	ModeDone    Mode = "done"
)

func isReadOnlyTool(name string) bool {
	return name == "read_file" || name == "list_dir" || name == "grep_search" || name == "run_command" || name == "manage_task" || name == "web"
}

func buildTools(mode Mode, regTools []llm.ToolDef, needsSessionName bool) []llm.ToolDef {
	var tools []llm.ToolDef
	if mode == ModeInspect {
		for _, t := range regTools {
			if isReadOnlyTool(t.Name) {
				tools = append(tools, t)
			}
		}
		tools = append(tools, llm.ToolDef{
			Name:        "enter_edit_mode",
			Description: "Switch from inspect mode to edit mode to unlock file writes and edits (write_file, multi_replace_in_file) and external tools. Provide a short goal for the edit.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"goal":{"type":"string"}},"required":["goal"]}`),
		})
	} else {
		hasRunCmd := false
		for _, t := range regTools {
			if t.Name == "run_command" {
				hasRunCmd = true
				break
			}
		}
		for _, t := range regTools {
			if hasRunCmd && t.Name == "list_dir" {
				continue
			}
			tools = append(tools, t)
		}
	}

	tools = append(tools, llm.ToolDef{
		Name:        "finish_response",
		Description: "Send the final response to the user and stop the agent loop.",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`),
	})
	if needsSessionName {
		tools = append(tools, llm.ToolDef{
			Name:        "set_session_name",
			Description: "Set a short 2-5 word title for this session based on the user's first message.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"session_name":{"type":"string"}},"required":["session_name"]}`),
		})
	}
	return tools
}
