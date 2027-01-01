package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"saki/internal/config"
	"saki/internal/llm"
	"saki/internal/target"
)

// Event represents a real-time agent lifecycle event for UIs (TUI, SSE, WS).
type Event struct {
	Type       string        `json:"type"` // "assistant", "tool_batch", "tool_call", "tool_result", "error", "done"
	Content    string        `json:"content,omitempty"`
	BatchSize  int           `json:"batch_size,omitempty"`
	ToolCall   *llm.ToolCall `json:"tool_call,omitempty"`
	ToolName   string        `json:"tool_name,omitempty"`
	ToolResult string        `json:"tool_result,omitempty"`
	Error      string        `json:"error,omitempty"`
}

// Session stores conversation history for a single client/thread.
type Session struct {
	ID         string        `json:"id"`
	Name       string        `json:"name,omitempty"`
	Mode       Mode          `json:"mode,omitempty"`
	Goal       string        `json:"goal,omitempty"`
	TargetDir  string        `json:"target_dir,omitempty"`
	Provider   string        `json:"provider,omitempty"`
	Model      string        `json:"model,omitempty"`
	Dir        string        `json:"-"`
	ScratchDir string        `json:"-"`
	CreatedAt  time.Time     `json:"created_at"`
	UpdatedAt  time.Time     `json:"updated_at"`
	Messages   []llm.Message `json:"messages"`
	// Compaction, when set, means ActiveMessages() (not Messages) is what
	// the model sees; Messages keeps the full un-compacted transcript.
	Compaction       *CompactionState `json:"compaction,omitempty"`
	SeenInstructions map[string]bool  `json:"seen_instructions,omitempty"`
	Plan             *PlanState       `json:"plan,omitempty"`
	mu               sync.Mutex
	eventMu          sync.Mutex
	notifications    *NotificationQueue
	schedules        *ScheduleManager
	activeRuns       atomic.Int32
	onEvent          func(Event)
}

// Notifications returns the session's NotificationQueue.
func (s *Session) Notifications() *NotificationQueue {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.notificationsLocked()
}

// notificationsLocked returns the session's NotificationQueue when s.mu is
// already held by the caller.
func (s *Session) notificationsLocked() *NotificationQueue {
	if s.notifications == nil {
		s.notifications = NewNotificationQueue()
	}
	return s.notifications
}

// Schedules returns the session's ScheduleManager.
func (s *Session) Schedules() *ScheduleManager {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.schedulesLocked()
}

func (s *Session) schedulesLocked() *ScheduleManager {
	if s.schedules == nil {
		s.schedules = NewScheduleManager()
	}
	return s.schedules
}

// SystemPromptBuilder builds fresh per-turn system instructions.
type SystemPromptBuilder func(ctx context.Context, sess *Session, provider, model string) string

// Agent orchestrates LLM calls and target tool execution.
type Agent struct {
	provider            llm.Provider
	registry            *target.Registry
	model               string
	maxTurns            int
	reasoningEffort     string
	systemPrompt        string
	systemPromptBuilder SystemPromptBuilder
	store               *SessionStore
	notifications       *NotificationQueue
	activeRuns          atomic.Int32

	mu       sync.RWMutex
	sessions map[string]*Session
}

// Notifications returns the agent's unified NotificationQueue.
func (a *Agent) Notifications() *NotificationQueue {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.notifications == nil {
		a.notifications = NewNotificationQueue()
	}
	return a.notifications
}

// New creates a new Agent instance. maxTurns <= 0 means infinite turns.
func New(provider llm.Provider, registry *target.Registry, model, systemPrompt string, maxTurns int) *Agent {
	return &Agent{
		provider:     provider,
		registry:     registry,
		model:        model,
		maxTurns:     maxTurns,
		systemPrompt: systemPrompt,
		sessions:     make(map[string]*Session),
	}
}

// SetStore attaches a persistent SessionStore to the agent.
func (a *Agent) SetStore(store *SessionStore) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.store = store
}

// SetSystemPromptBuilder registers a dynamic per-turn system prompt
// builder used on every LLM request instead of a static startup prompt.
func (a *Agent) SetSystemPromptBuilder(fn SystemPromptBuilder) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.systemPromptBuilder = fn
}

// SetProvider hot-swaps the active LLM provider and model.
func (a *Agent) SetProvider(p llm.Provider, model string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.provider = p
	if model != "" {
		a.model = model
	}
}

// SetModel hot-swaps the active model.
func (a *Agent) SetModel(model string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.model = model
}

// SetMaxTurns updates the maximum turns per run (<= 0 means infinite).
func (a *Agent) SetMaxTurns(n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.maxTurns = n
}

// SetReasoningEffort sets the reasoning effort sent on LLM requests ("" = provider default).
func (a *Agent) SetReasoningEffort(effort string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.reasoningEffort = effort
}

// ReasoningEffort returns the current reasoning effort setting.
func (a *Agent) ReasoningEffort() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.reasoningEffort
}

// Store returns the attached persistent SessionStore, if any.
func (a *Agent) Store() *SessionStore {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.store
}

// ProviderName returns the active provider name.
func (a *Agent) ProviderName() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.provider.Name()
}

// Model returns the active model name.
func (a *Agent) Model() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.model
}

// LoadSession registers an existing session in memory.
func (a *Agent) LoadSession(s *Session) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sessions[s.ID] = s
}

// GetOrCreateSession returns an existing session or creates a new one.
// EmitSessionEvent delivers an event to the active listener of sessionID, if any.
func (a *Agent) EmitSessionEvent(sessionID string, ev Event) bool {
	if a == nil || sessionID == "" {
		return false
	}
	a.mu.RLock()
	sess := a.sessions[sessionID]
	a.mu.RUnlock()
	if sess == nil {
		return false
	}
	sess.eventMu.Lock()
	fn := sess.onEvent
	sess.eventMu.Unlock()
	if fn == nil {
		return false
	}
	fn(ev)
	return true
}

func (a *Agent) GetOrCreateSession(id string) *Session {
	if id == "" {
		id = fmt.Sprintf("sess_%d", time.Now().UnixNano())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if s, ok := a.sessions[id]; ok {
		return s
	}
	now := time.Now()
	s := &Session{
		ID:        id,
		CreatedAt: now,
		UpdatedAt: now,
		Messages: []llm.Message{
			{Role: llm.RoleSystem, Content: a.systemPrompt},
		},
	}
	a.sessions[id] = s
	return s
}

// ListSessions returns all active session IDs.
func (a *Agent) ListSessions() []*Session {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]*Session, 0, len(a.sessions))
	for _, s := range a.sessions {
		out = append(out, s)
	}
	return out
}

// Registry exposes the attached target registry.
func (a *Agent) Registry() *target.Registry {
	return a.registry
}

// Run executes the agent loop for a user message, streaming events to onEvent.
func (a *Agent) Run(ctx context.Context, sessionID, userInput string, onEvent func(Event)) (string, error) {
	return a.RunWithImages(ctx, sessionID, userInput, nil, onEvent)
}

func (a *Agent) RunWithImages(ctx context.Context, sessionID, userInput string, images []llm.ImagePart, onEvent func(Event)) (string, error) {
	sess := a.GetOrCreateSession(sessionID)
	sess.mu.Lock()
	defer sess.mu.Unlock()

	sess.Messages = append(sess.Messages, llm.Message{
		Role:    llm.RoleUser,
		Content: userInput,
		Images:  images,
	})
	mode := ModeInspect
	sess.Mode = mode
	sess.Goal = ""
	sess.UpdatedAt = time.Now()
	if onEvent != nil {
		onEvent(Event{Type: "mode", Content: string(mode)})
	}

	allTools := a.registry.Tools()
	// Enforce per-tool enable/disable overrides (~/.config/saki/tools.json,
	// also writable via POST /v1/tools). Re-read each run so server-side
	// toggles take effect without a restart.
	if tcfg, err := config.LoadToolsConfig(); err == nil && len(tcfg.Disabled) > 0 {
		filtered := allTools[:0]
		for _, t := range allTools {
			if tcfg.IsEnabled(t.Name) {
				filtered = append(filtered, t)
			}
		}
		allTools = filtered
	}
	var finalContent string

	a.mu.RLock()
	prov := a.provider
	model := a.model
	store := a.store
	reasoningEffort := a.reasoningEffort
	spBuilder := a.systemPromptBuilder
	a.mu.RUnlock()

	tracker := target.NewInstructionTracker(preseenInstructionPaths(sess.TargetDir, sess.SeenInstructions)...)
	ctx = target.WithInstructionTracker(ctx, tracker)

	sess.Provider = prov.Name()
	sess.Model = model
	if store != nil {
		sess.TargetDir = store.targetDir
		if _, err := store.ensureDir(sess); err == nil {
			if sess.ScratchDir != "" {
				ctx = target.WithScratchDir(ctx, sess.ScratchDir)
			}
			if sess.Dir != "" {
				ctx = target.WithTaskDir(ctx, sess.Dir+"/tasks")
			}
		}
		_ = store.Save(sess)
	}

	a.activeRuns.Add(1)
	defer a.activeRuns.Add(-1)
	sess.activeRuns.Add(1)
	sess.eventMu.Lock()
	sess.onEvent = onEvent
	sess.eventMu.Unlock()
	defer func() {
		sess.activeRuns.Add(-1)
		sess.eventMu.Lock()
		sess.onEvent = nil
		sess.eventMu.Unlock()
	}()
	ctx = target.WithSessionID(ctx, sess.ID)
	nq := sess.notificationsLocked()
	schedMgr := sess.schedulesLocked()
	repeatGuard := newToolRepeatGuard()

	// Hook background task completions into the owning session's NotificationQueue
	// and emit a task_done event to that session's active listener.
	for _, tgt := range a.registry.Targets() {
		if lt, ok := tgt.(*target.LocalTarget); ok && lt.Tasks() != nil {
			lt.Tasks().SetOnDone(func(info target.TaskInfo) {
				xml := info.NotificationXML()
				targetSess := sess
				if info.SessionID != "" {
					a.mu.RLock()
					found := a.sessions[info.SessionID]
					a.mu.RUnlock()
					if found != nil {
						targetSess = found
					}
				}
				targetNQ := targetSess.Notifications()
				if a.notifications != nil {
					a.notifications.mu.Lock()
					wake := a.notifications.onWake
					a.notifications.mu.Unlock()
					if wake != nil {
						targetNQ.SetOnWake(wake)
					}
				}
				targetNQ.Push(xml, targetSess.activeRuns.Load() == 0)
				if targetSess == sess {
					schedMgr.NotifyEvent(info.TaskID)
				} else {
					targetSess.Schedules().NotifyEvent(info.TaskID)
				}
				targetSess.eventMu.Lock()
				evFn := targetSess.onEvent
				targetSess.eventMu.Unlock()
				if evFn != nil {
					evFn(Event{
						Type:       "task_done",
						ToolName:   info.TaskID,
						Content:    xml,
						ToolResult: info.Status,
					})
				}
			})
		}
	}

	if sess.Name == "" {
		ensureTitleAsync(prov, model, sess, userInput, store)
	}

	// Assemble system context once per run so edits to AGENTS.md,
	// sysprompt.json, settings, or model/provider take effect without
	// re-scanning disk or invalidating prompt prefix caches on every tool turn.
	if spBuilder != nil {
		if fresh := spBuilder(ctx, sess, prov.Name(), model); fresh != "" {
			if len(sess.Messages) > 0 && sess.Messages[0].Role == llm.RoleSystem {
				sess.Messages[0].Content = fresh
			} else {
				sess.Messages = append([]llm.Message{{Role: llm.RoleSystem, Content: fresh}}, sess.Messages...)
			}
		}
	}

	for turn := 0; a.maxTurns <= 0 || turn < a.maxTurns; turn++ {
		if notePrompt := nq.DrainPrompt(); notePrompt != "" {
			sess.Messages = append(sess.Messages, llm.Message{
				Role:    llm.RoleUser,
				Content: notePrompt,
			})
			sess.UpdatedAt = time.Now()
			_ = store.Save(sess)
		}
		// Auto-compaction: when the active context crosses the configured
		// fill ratio (default 93% of the resolved context window), replace
		// older history with a summary. Full transcript stays on disk;
		// ActiveMessages() below is the compacted view. Best-effort: a
		// failed compaction leaves the un-compacted context in place.
		if _, cerr := a.compactLocked(ctx, sess, onEvent, true); cerr != nil && onEvent != nil {
			onEvent(Event{Type: "error", Error: "auto-compaction: " + cerr.Error()})
		}
		var resp llm.ChatResponse
		var err error
		reqMsgs := sess.ActiveMessages()
		if sess.Plan != nil && len(sess.Plan.Steps) > 0 {
			if planNote := sess.Plan.FormatForSystem(); planNote != "" {
				reqMsgs = append(append([]llm.Message(nil), reqMsgs...), llm.Message{
					Role:    llm.RoleUser,
					Content: planNote,
				})
			}
		}
		req := llm.ChatRequest{
			Model:           model,
			Messages:        reqMsgs,
			Tools:           buildTools(mode, allTools),
			ReasoningEffort: reasoningEffort,
		}
		backoffs := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second}
		for attempt := 0; attempt <= len(backoffs); attempt++ {
			if rsp, ok := prov.(llm.ReasoningStreamProvider); ok && onEvent != nil {
				resp, err = rsp.ChatStreamReasoning(ctx, req, func(delta string) {
					onEvent(Event{Type: "assistant_delta", Content: delta})
				}, func(delta string) {
					onEvent(Event{Type: "reasoning_delta", Content: delta})
				})
			} else if sp, ok := prov.(llm.StreamingProvider); ok && onEvent != nil {
				resp, err = sp.ChatStream(ctx, req, func(delta string) {
					onEvent(Event{Type: "assistant_delta", Content: delta})
				})
			} else {
				resp, err = prov.Chat(ctx, req)
			}
			if err == nil || ctx.Err() != nil || attempt == len(backoffs) || !isRetryable(err) {
				break
			}
			wait := backoffs[attempt]
			if onEvent != nil {
				onEvent(Event{
					Type:    "retry",
					Content: fmt.Sprintf("Retrying %d/%d in %s", attempt+1, len(backoffs), wait),
					Error:   err.Error(),
				})
			}
			select {
			case <-ctx.Done():
				err = ctx.Err()
				break
			case <-time.After(wait):
			}
		}
		if err != nil {
			sess.UpdatedAt = time.Now()
			_ = store.Save(sess)
			if onEvent != nil {
				onEvent(Event{Type: "error", Error: err.Error()})
			}
			return "", err
		}

		msg := resp.Message
		if msg.Role == "" {
			msg.Role = llm.RoleAssistant
		}
		sess.Messages = append(sess.Messages, msg)

		if msg.Reasoning != "" && onEvent != nil {
			onEvent(Event{Type: "reasoning", Content: msg.Reasoning})
		}
		if msg.Content != "" {
			finalContent = msg.Content
			if onEvent != nil {
				onEvent(Event{Type: "assistant", Content: msg.Content})
			}
		}

		if len(msg.ToolCalls) == 0 {
			if sess.Name == "" {
				sess.Name = fallbackSessionName(userInput)
			}
			sess.Mode = ModeDone
			sess.UpdatedAt = time.Now()
			_ = store.Save(sess)
			if onEvent != nil {
				onEvent(Event{Type: "mode", Content: string(ModeDone)})
				onEvent(Event{Type: "done", Content: finalContent})
			}
			return finalContent, nil
		}

		if onEvent != nil {
			batch := 0
			for i := range msg.ToolCalls {
				n := msg.ToolCalls[i].Name
				if n != "finish_response" && n != "enter_edit_mode" {
					batch++
				}
			}
			if batch > 0 {
				onEvent(Event{Type: "tool_batch", BatchSize: batch})
			}
		}

		for i := range msg.ToolCalls {
			tc := msg.ToolCalls[i]
			if onEvent != nil {
				onEvent(Event{Type: "tool_call", ToolCall: &tc, ToolName: tc.Name})
			}

			var result string
			if tc.Name == "finish_response" {
				var p struct {
					Text string `json:"text"`
				}
				if err := json.Unmarshal(tc.Arguments, &p); err == nil {
					finalContent = p.Text
				}
				if sess.Name == "" {
					sess.Name = fallbackSessionName(userInput)
				}
				sess.Messages = append(sess.Messages, llm.Message{
					Role:       llm.RoleTool,
					ToolCallID: tc.ID,
					Name:       tc.Name,
					Content:    "done",
				})
				if finalContent != "" {
					sess.Messages = append(sess.Messages, llm.Message{
						Role:    llm.RoleAssistant,
						Content: finalContent,
					})
				}
				sess.Mode = ModeDone
				sess.UpdatedAt = time.Now()
				_ = store.Save(sess)
				if onEvent != nil {
					if finalContent != "" {
						onEvent(Event{Type: "assistant", Content: finalContent})
					}
					onEvent(Event{Type: "mode", Content: string(ModeDone)})
					onEvent(Event{Type: "done", Content: finalContent})
				}
				return finalContent, nil
			} else if tc.Name == "plan_create" {
				if mode != ModeInspect {
					result = "error: plan_create is only available in inspect/planner mode"
				} else {
					var p struct {
						Steps []string `json:"steps"`
					}
					if err := json.Unmarshal(tc.Arguments, &p); err != nil || len(p.Steps) == 0 {
						result = "error: steps array is required"
					} else {
						sess.Plan = CreatePlan(p.Steps)
						result = fmt.Sprintf("plan created (%d steps); step 1 running", len(sess.Plan.Steps))
						if onEvent != nil {
							onEvent(Event{
								Type:       "plan",
								ToolName:   "create",
								ToolResult: "created",
								Content:    sess.Plan.MarshalString(),
							})
						}
					}
				}
			} else if tc.Name == "plan_update" {
				if mode != ModeInspect {
					result = "error: plan_update is only available in inspect/planner mode"
				} else {
					var p struct {
						Step   int    `json:"step"`
						Status string `json:"status"`
						Info   string `json:"info"`
					}
					if err := json.Unmarshal(tc.Arguments, &p); err != nil {
						result = "error: invalid plan_update arguments"
					} else if err := sess.Plan.UpdateStep(p.Step, PlanStepStatus(strings.ToLower(p.Status)), p.Info); err != nil {
						result = "error: " + err.Error()
					} else {
						result = fmt.Sprintf("plan step %d -> %s", p.Step, p.Status)
						if onEvent != nil {
							onEvent(Event{
								Type:       "plan",
								ToolName:   fmt.Sprintf("%d", p.Step),
								ToolResult: strings.ToLower(p.Status),
								Content:    sess.Plan.MarshalString(),
							})
						}
					}
				}
			} else if tc.Name == "schedule" {
				var spec ScheduleSpec
				if err := json.Unmarshal(tc.Arguments, &spec); err != nil {
					result = "error: invalid schedule arguments: " + err.Error()
				} else if info, err := schedMgr.Create(ctx, spec, nq); err != nil {
					result = "error: " + err.Error()
				} else {
					result = formatScheduleJSON(map[string]any{
						"status":      "scheduled",
						"schedule_id": info.ID,
						"kind":        info.Kind,
						"next_fire":   info.NextFireAt.Format(time.RFC3339),
						"condition":   info.TimerCondition,
					})
				}
			} else if tc.Name == "manage_task" && strings.Contains(string(tc.Arguments), "sched_") {
				var mp struct {
					Action string `json:"action"`
					TaskID string `json:"task_id"`
				}
				_ = json.Unmarshal(tc.Arguments, &mp)
				if mp.Action == "kill" && strings.HasPrefix(mp.TaskID, "sched_") {
					if schedMgr.Cancel(mp.TaskID) {
						result = fmt.Sprintf("cancelled schedule %s", mp.TaskID)
					} else {
						result = fmt.Sprintf("error: schedule %s not found", mp.TaskID)
					}
				} else {
					var execErr error
					result, execErr = a.registry.Execute(ctx, tc.Name, tc.Arguments)
					if execErr != nil {
						result = "error: " + execErr.Error()
					}
				}
			} else if tc.Name == "enter_edit_mode" {
				var p struct {
					Goal string `json:"goal"`
				}
				_ = json.Unmarshal(tc.Arguments, &p)
				mode = ModeEdit
				sess.Mode = mode
				sess.Goal = strings.TrimSpace(p.Goal)
				result = "entered edit mode"
				if onEvent != nil {
					onEvent(Event{Type: "mode", Content: string(mode), ToolResult: sess.Goal})
				}
			} else if mode == ModeInspect && !isReadOnlyTool(tc.Name) {
				result = fmt.Sprintf("error: %s is locked in inspect mode; call enter_edit_mode(goal) first", tc.Name)
			} else {
				var execErr error
				execCtx := ctx
				if tc.Name == "read_file" {
					if caps, cerr := config.LoadCapabilities(); cerr == nil && caps.IsMultimodal(model) {
						execCtx = target.WithMultimodal(execCtx, true)
					}
				}
				var cmdFinished atomic.Bool
				if onEvent != nil && tc.Name == "run_command" {
					toolName := tc.Name
					execCtx = target.WithCommandOutput(ctx, func(chunk string) {
						if !cmdFinished.Load() {
							onEvent(Event{Type: "tool_output", ToolName: toolName, Content: chunk})
						}
					})
				}
				result, execErr = a.registry.Execute(execCtx, tc.Name, tc.Arguments)
				cmdFinished.Store(true)
				if execErr != nil {
					result = "error: " + execErr.Error()
				} else if tc.Name == "manage_task" && strings.Contains(string(tc.Arguments), `"list"`) {
					if scheds := schedMgr.List(); len(scheds) > 0 {
						result += "\n\nSchedules:\n" + formatScheduleJSON(scheds)
					}
				} else if nudge := repeatGuard.Check(tc.Name, tc.Arguments); nudge != "" {
					result += nudge
				}
			}

			var pendingImg *llm.ImagePart
			if strings.HasPrefix(result, "\x00IMAGE:") && strings.HasSuffix(result, "\x00") {
				inner := result[len("\x00IMAGE:") : len(result)-1]
				parts := strings.SplitN(inner, ":", 3)
				if len(parts) == 3 {
					pendingImg = &llm.ImagePart{
						MIMEType: parts[0],
						Name:     parts[1],
						Data:     parts[2],
					}
					result = fmt.Sprintf("Read image %s (attached for vision inspection)", parts[1])
				}
			}

			if onEvent != nil {
				onEvent(Event{Type: "tool_result", ToolName: tc.Name, ToolResult: result})
			}

			sess.Messages = append(sess.Messages, llm.Message{
				Role:       llm.RoleTool,
				ToolCallID: tc.ID,
				Name:       tc.Name,
				Content:    result,
			})
			sess.SeenInstructions = tracker.Snapshot()
			if pendingImg != nil {
				sess.Messages = append(sess.Messages, llm.Message{
					Role:    llm.RoleUser,
					Content: fmt.Sprintf("<system type=\"image\">Image attached from read_file: %s</system>", pendingImg.Name),
					Images:  []llm.ImagePart{*pendingImg},
				})
			}
			sess.UpdatedAt = time.Now()
			_ = store.Save(sess)
		}
	}

	err := fmt.Errorf("exceeded max turns (%d)", a.maxTurns)
	sess.UpdatedAt = time.Now()
	_ = store.Save(sess)
	if onEvent != nil {
		onEvent(Event{Type: "error", Error: err.Error()})
	}
	return finalContent, err
}

func isRetryable(err error) bool {
	s := err.Error()
	for _, code := range []string{"(400)", "(401)", "(403)", "(404)", "status code: 400", "status code: 401", "status code: 403", "status code: 404", "x509:", "certificate signed by unknown authority", "tls: failed to verify certificate"} {
		if strings.Contains(s, code) {
			return false
		}
	}
	return true
}

func fallbackSessionName(input string) string {
	s := strings.Join(strings.Fields(input), " ")
	if len(s) > 36 {
		return s[:36] + "..."
	}
	if s == "" {
		return "Untitled session"
	}
	return s
}
