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

func buildTools(mode Mode, regTools []llm.ToolDef) []llm.ToolDef {
	var tools []llm.ToolDef
	if mode == ModeInspect {
		for _, t := range regTools {
			if isReadOnlyTool(t.Name) {
				tools = append(tools, t)
			}
		}
		tools = append(tools,
			llm.ToolDef{
				Name:        "plan_create",
				Description: "Create a multi-step plan before starting edits or complex work. Step 1 starts running immediately.",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"steps":{"type":"array","items":{"type":"string"},"description":"Ordered list of concise step titles"}},"required":["steps"]}`),
			},
			llm.ToolDef{
				Name:        "plan_update",
				Description: "Update a planned step's status ('done', 'running', or 'pending') with optional short info. Marking a step done automatically starts the next pending step.",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"step":{"type":"integer","description":"1-based step number"},"status":{"type":"string","enum":["done","running","pending"]},"info":{"type":"string","description":"Optional short note on what completed or changed"}},"required":["step","status"]}`),
			},
			llm.ToolDef{
				Name:        "enter_edit_mode",
				Description: "Switch from inspect mode to edit mode to unlock file writes and edits (write_file, multi_replace_in_file) and external tools. Only call this when the user explicitly asked to create, edit, or modify files — never for questions or hypothetical discussions. Provide a short goal for the edit.",
				Parameters:  json.RawMessage(`{"type":"object","properties":{"goal":{"type":"string"}},"required":["goal"]}`),
			},
		)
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

	tools = append(tools,
		llm.ToolDef{
			Name:        "schedule",
			Description: "Schedule a one-shot timer (DurationSeconds), sub-minute recurring interval (IntervalSeconds, e.g. 10 for every 10s), or 5-field cron job (CronExpression) that notifies you via Prompt. Mutually exclusive: set exactly one of DurationSeconds, IntervalSeconds, or CronExpression. Returns immediately with schedule_id; end your turn to wait for notifications. TimerCondition ('never', 'any', or a background task_id) cancels the schedule early when a matching completion arrives.",
			Parameters:  json.RawMessage(`{"type":"object","required":["Prompt"],"properties":{"Prompt":{"type":"string","description":"Message sent as a wakeup notification when the timer, interval, or cron triggers."},"DurationSeconds":{"type":"integer","description":"Seconds to wait for a one-shot timer."},"IntervalSeconds":{"type":"integer","description":"Seconds between recurring ticks (for sub-minute intervals like 10s)."},"TimerCondition":{"type":"string","description":"Cancels the schedule early when a matching message/task arrives: 'never' (default), 'any', or a background task_id."},"CronExpression":{"type":"string","description":"Standard 5-field cron expression (1-minute minimum resolution, e.g. '*/5 * * * *')."},"ExactTiming":{"type":"boolean","description":"Cron only. Set true to disable jitter."},"IsDaemon":{"type":"boolean","description":"Keep firing across idle turns."},"MaxIterations":{"type":"integer","description":"Maximum triggers before stopping (0 = unlimited)."}}}`),
		},
		llm.ToolDef{
			Name:        "finish_response",
			Description: "Send the final response to the user and stop the agent loop.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`),
		},
	)
	return tools
}
