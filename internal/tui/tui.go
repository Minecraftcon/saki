package tui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"saki/internal/agent"
	"saki/internal/config"
	"saki/internal/llm"
	"saki/internal/target"
	"saki/internal/tui/components"
)

const (
	dim   = "\033[2m"
	bold  = "\033[1m"
	reset = "\033[0m"
)

type slashCommand struct {
	name string
	desc string
}

var commands = []slashCommand{
	{name: "/models", desc: "switch active model"},
	{name: "/provider", desc: "switch LLM provider"},
	{name: "/reasoning", desc: "configure reasoning controls"},
	{name: "/vision", desc: "toggle multimodal image support"},
	{name: "/sessions", desc: "list and resume sessions"},
	{name: "/compact", desc: "compact context (auto at 85% full)"},
	{name: "/settings", desc: "configure module settings"},
	{name: "/targets", desc: "list attached targets"},
	{name: "/tools", desc: "list available tools"},
	{name: "/help", desc: "show available commands"},
	{name: "/exit", desc: "quit saki"},
	{name: "/quit", desc: "quit saki"},
}

var brailleFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
var playfulStatuses = []string{
	"initializing", "thinking", "pondering", "connecting dots",
	"reading the room", "sketching a plan", "wiring neurons", "checking context",
	"tracing paths", "synthesizing", "calibrating", "aligning tokens",
	"brewing ideas", "scanning horizon", "mapping dependencies", "weighing options",
	"crafting response", "polishing thoughts", "untangling threads", "focusing",
}

// runTips cycles through shortcut hints beneath the spinner while a run is active.
// One tip is shown per ~7s (80ms tick -> ~88 ticks per tip).
var runTips = []string{
	"Ctrl+O: expand output",
	"Esc ×2: cancel run",
	"Ctrl+C ×2: exit saki",
	"Alt+Enter: newline",
	"Ctrl+L: refresh screen",
	"Ctrl+E: open editor",
	"PgUp/PgDn: scroll",
	"/settings: configure",
	"/providers: switch provider",
}

// Options configures the TUI.
type Options struct {
	Agent     *agent.Agent
	Models    config.ModelsConfig
	Store     *agent.SessionStore
	BaseURL   string
	Verbose   bool
	SessionID string
	// ServerURL, when set, routes backend operations (model
	// fetching, provider creation) through a saki serve daemon over
	// HTTP instead of calling config/llm packages in-process.
	ServerURL string
}

type agentEvMsg struct{ ev agent.Event }

// asyncKind identifies background operations whose results return to
// the UI loop over asyncCh (network calls must never block the event
// loop — on mobile that froze touch/keyboard for the whole request,
// then replayed every queued keypress at once).
type asyncKind int

const (
	asyncFetchModels asyncKind = iota
	asyncInitialState
	asyncSessions
	asyncInfo
	asyncSetModel
	asyncSwitchProvider
)

type asyncResult struct {
	kind     asyncKind
	gen      int // fetch generation; stale results (post-cancel) are dropped
	provName string
	baseURL  string
	fetched  []string
	err      error
	add      *pendingAddProvider // non-nil: continuation of /provider + Add new
	// remote-mode payloads
	sessions    []*agent.Session
	targets     []remoteTargetInfo
	tools       []remoteToolInfo
	modelsState *remoteModelsState
	settings    map[string]any
	selModel    string
	selProvider string
	count       int
}

// pendingAddProvider carries the /provider add-new form state across
// the asynchronous model fetch.
type pendingAddProvider struct {
	name          string
	kind          string
	base          string
	key           string
	contextTokens int
}

type app struct {
	ctx             context.Context
	opts            Options
	ui              *components.Manager
	sv              *components.ScreenView
	settingsVals    map[string]any
	theme           components.Theme
	customProviders map[string]config.CustomProvider
	activeProvName  string
	sessionID       string

	transcript      strings.Builder
	streamBuf       strings.Builder
	streaming       bool
	reasoningBuf    strings.Builder
	reasoningActive bool
	reasoningStart  time.Time
	// Live compaction streaming (compaction_delta events -> draw block).
	compactionBuf    strings.Builder
	compactionActive bool
	// Cached context-usage estimate for the status line (recomputed only
	// when the session grows / compacts / switches model).
	usageKey   string
	usageUsed  int
	usageLimit int
	usageRatio float64
	// Draw-skip + stream-render caches (mobile responsiveness): a
	// draw whose fingerprint matches the previous frame is skipped,
	// and the glamour render of the streaming buffer is reused while
	// the buffer is unchanged (80ms spinner ticks otherwise
	// re-render the whole partial reply every tick).
	lastDrawKey     string
	streamRenderKey string
	streamRenderVal string
	// Async backend operations (model fetching): running off-loop,
	// Esc-cancellable via fetchCancel, generation-guarded.
	asyncCh     chan asyncResult
	fetching    bool
	fetchGen    int
	fetchCancel context.CancelFunc
	// remote is non-nil in daemon-client mode (--server /
	// SAKI_SERVER_URL): the TUI only renders; the daemon applies.
	remote        *remoteAPI
	cmdLiveBuf    strings.Builder
	cmdLiveCmd    string
	cmdLiveActive bool
	cmdRunning    bool
	running       bool
	runCancel     context.CancelFunc
	toolCount     int
	lastArgs      []byte
	pendingArgs   map[string][]byte
	lastW         int
	lastH         int
	statusMsg     string
	activeGoal    string
	toolStart     time.Time // when the current tool started executing (for elapsed display); zero = none
	spinFrame     int
	spinTick      int

	buf           []rune
	draft         []rune
	cursor        int
	history       []string
	histIdx       int
	cmdSel        int
	ctrlCHint     bool
	ctrlCAt       time.Time
	escHint       bool
	escAt         time.Time
	expanded      bool
	pasting       bool
	pasteStart    int
	pasteEnd      int
	activeQuick   components.QuickMenu
	pendingImages []llm.ImagePart

	// outsideAsks carries human-in-the-loop outside-write approval
	// requests from the agent goroutine to the UI loop, which shows the
	// OutsideWriteQuickMenu and answers on resp.
	outsideAsks chan outsideAskRequest
}

type outsideAskRequest struct {
	path string
	resp chan<- target.OutsideWriteDecision
}

// Run starts the tcell v2 terminal UI with alternate screen buffer, mouse scrollback, and natural inline flow.
func Run(ctx context.Context, opts Options) error {
	sv, err := components.NewScreenView()
	if err != nil {
		return err
	}
	defer sv.Close()

	ui := components.NewManager()
	settingsVals := components.LoadSettings()
	if v, ok := settingsVals["tools.verbose"].(bool); ok {
		opts.Verbose = v
	}
	activeTheme := components.ThemeByName("default")
	if name, ok := settingsVals["appearance.theme"].(string); ok && name != "" {
		activeTheme = components.ThemeByName(name)
	}
	components.SetOverlayTheme(activeTheme)
	if opts.Models == nil {
		opts.Models = config.DefaultModels()
	}
	customProviders, _ := config.LoadProviders()
	activeProvName := config.LoadState().Provider
	if activeProvName == "" {
		activeProvName = opts.Agent.ProviderName()
	}

	ap := &app{
		ctx:             ctx,
		opts:            opts,
		ui:              ui,
		sv:              sv,
		settingsVals:    settingsVals,
		theme:           activeTheme,
		customProviders: customProviders,
		activeProvName:  activeProvName,
		sessionID:       fmt.Sprintf("tui-%d", time.Now().Unix()),
		outsideAsks:     make(chan outsideAskRequest, 4),
		asyncCh:         make(chan asyncResult, 4),
	}
	// Human-in-the-loop: outside-workspace writes block on the
	// OutsideWriteQuickMenu shown by the UI loop (see requestOutsideApproval).
	for _, t := range opts.Agent.Registry().Targets() {
		if lt, ok := t.(*target.LocalTarget); ok {
			lt.SetOutsideWriteApprover(ap.requestOutsideApproval)
			lt.SetOutsideWriteSource("tui-quickmenu")
		}
	}
	ap.applySettings()

	// Daemon-client mode: the daemon applies; this TUI only renders
	// and fetches display state from it (async, off-loop).
	if strings.TrimSpace(opts.ServerURL) != "" {
		ap.remote = newRemoteAPI(opts.ServerURL)
		ap.startInitialFetch()
	}

	a := opts.Agent
	if opts.SessionID != "" {
		sess := a.GetOrCreateSession(opts.SessionID)
		ap.sessionID = sess.ID
		if len(sess.Messages) > 1 {
			ap.appendTranscript(fmt.Sprintf("%sresumed: %s%s\n\n", dim, sess.ID, reset))
			ap.replaySession(sess)
		}
	}

	termEvents := make(chan tcell.Event, 32)
	// Overlays run synchronously on this goroutine and block in the
	// event source, so the main loop cannot observe ctx.Done() (SIGINT)
	// while one is open. Return a nil event on cancellation instead;
	// every overlay treats nil as "abort", unwinding back here where
	// the loop sees ctx.Done() and restores the terminal.
	components.SetOverlayEventSource(func() tcell.Event {
		select {
		case ev := <-termEvents:
			return ev
		case <-ctx.Done():
			return nil
		}
	})
	go func() {
		for {
			ev := sv.Screen.PollEvent()
			if ev == nil {
				return
			}
			select {
			case termEvents <- ev:
			case <-ctx.Done():
				return
			}
		}
	}()

	agentEvents := make(chan agentEvMsg, 64)
	agentDone := make(chan error, 1)
	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()

	ap.draw()

	for {
		select {
		case <-ctx.Done():
			return nil

		case <-ticker.C:
			redraw := false
			if ap.running || ap.fetching {
				ap.spinFrame++
				ap.spinTick++
				redraw = true
			}
			if sv.TickAutoScroll() {
				redraw = true
			}
			if redraw {
				ap.draw()
			}

		case msg := <-agentEvents:
			ap.handleAgentEvent(msg.ev)
			ap.draw()

		case res := <-ap.asyncCh:
			ap.handleAsyncResult(res)
			ap.draw()

		case req := <-ap.outsideAsks:
			resp := req.resp
			ap.activeQuick = &components.OutsideWriteQuickMenu{
				Pos:   components.QuickMenuBelow,
				Path:  req.path,
				Index: 1, // safe default: No
				OnAction: func(action string, q *components.OutsideWriteQuickMenu) {
					dec := target.OutsideWriteDecision(action)
					label := action
					for i, a := range components.OutsideWriteOptionActions {
						if a == action {
							label = components.OutsideWriteOptions[i]
							break
						}
					}
					ap.appendTranscript(fmt.Sprintf("%soutside write %s -> %s%s\n", dim, req.path, label, reset))
					select {
					case resp <- dec:
					default:
					}
				},
			}
			ap.draw()

		case <-agentDone:
			ap.running = false
			ap.runCancel = nil
			ap.escHint = false
			ap.streaming = false
			ap.streamBuf.Reset()
			ap.reasoningActive = false
			ap.reasoningBuf.Reset()
			ap.compactionActive = false
			ap.compactionBuf.Reset()
			ap.cmdLiveActive = false
			ap.cmdLiveBuf.Reset()
			ap.statusMsg = ""
			ap.activeGoal = ""
			ap.toolStart = time.Time{}
			ap.toolCount = 0
			ap.draw()

		case ev := <-termEvents:
			switch e := ev.(type) {
			case *tcell.EventResize:
				sv.Screen.Sync()
				ap.recompose()
				ap.draw()

			case *tcell.EventPaste:
				if e.Start() {
					ap.pasting = true
					ap.pasteStart = ap.cursor
				} else {
					ap.pasting = false
					if ap.cursor > ap.pasteStart {
						pasted := string(ap.buf[ap.pasteStart:ap.cursor])
						if strings.Count(pasted, "\n") >= 6 {
							ap.pasteEnd = ap.cursor
						}
					}
				}

			case *tcell.EventMouse:
				btns := e.Buttons()
				if btns&tcell.WheelUp != 0 {
					sv.ClearSelection()
					sv.ScrollUp(3)
					ap.draw()
				} else if btns&tcell.WheelDown != 0 {
					sv.ClearSelection()
					sv.ScrollDown(3)
					ap.draw()
				} else if sv.HandleSelection(e) {
					ap.draw()
				}

			case *tcell.EventKey:
				if quit := ap.handleKey(e, agentEvents, agentDone); quit {
					return nil
				}
				ap.draw()
			}
		}
	}
}

func (ap *app) appendTranscript(s string) {
	ap.transcript.WriteString(s)
}

func (ap *app) handleAgentEvent(ev agent.Event) {
	switch ev.Type {
	case "compaction":
		ap.compactionActive = false
		ap.compactionBuf.Reset()
		w, _ := ap.sv.Screen.Size()
		ap.appendTranscript("\n" + ap.compactionBlockString(ev.Content, w, true) + "\n\n")
	case "compaction_delta":
		if !ap.compactionActive {
			ap.compactionActive = true
			ap.compactionBuf.Reset()
		}
		ap.compactionBuf.WriteString(ev.Content)
	case "compact_noop":
		ap.appendTranscript(fmt.Sprintf("%s%s%s\n\n", dim, ev.Content, reset))
	case "reasoning_delta":
		if !ap.reasoningShown() {
			return
		}
		if !ap.reasoningActive {
			ap.reasoningActive = true
			ap.reasoningStart = time.Now()
		}
		ap.reasoningBuf.WriteString(ev.Content)
	case "reasoning":
		if !ap.reasoningShown() {
			ap.reasoningActive = false
			ap.reasoningBuf.Reset()
			return
		}
		if ap.reasoningActive {
			secs := int(time.Since(ap.reasoningStart).Seconds())
			if secs < 1 {
				secs = 1
			}
			w, _ := ap.sv.Screen.Size()
			ap.appendTranscript(ap.formatReasoningBlock(ev.Content, secs, ap.expanded, w, false))
			ap.reasoningActive = false
			ap.reasoningBuf.Reset()
		}
	case "assistant_delta":
		ap.streaming = true
		ap.streamBuf.WriteString(ev.Content)
	case "mode":
		if ev.Content == string(agent.ModeInspect) || ev.Content == string(agent.ModeDone) {
			ap.activeGoal = ""
		} else if ev.ToolResult != "" {
			ap.activeGoal = ev.ToolResult
		}
	case "tool_batch":
		ap.toolCount = ev.BatchSize
		if ev.BatchSize > 1 {
			ap.statusMsg = fmt.Sprintf("Preparing toolcalls (%d)", ev.BatchSize)
		} else {
			ap.statusMsg = ""
		}
	case "tool_call":
		if ev.ToolCall != nil {
			ap.lastArgs = ev.ToolCall.Arguments
			if ap.pendingArgs == nil {
				ap.pendingArgs = make(map[string][]byte)
			}
			if ev.ToolCall.ID != "" {
				ap.pendingArgs[ev.ToolCall.ID] = ev.ToolCall.Arguments
			}
		}
		if ap.toolCount <= 1 && (ev.ToolName == "write_file" || ev.ToolName == "multi_replace_in_file") {
			ap.statusMsg = "Preparing toolcalls (1)"
		}
		if ev.ToolName == "run_command" && ev.ToolCall != nil {
			ap.cmdRunning = true
			var p struct {
				Command string `json:"command"`
			}
			if json.Unmarshal(ev.ToolCall.Arguments, &p) == nil && p.Command != "" {
				ap.cmdLiveCmd = strings.Join(strings.Fields(p.Command), " ")
			}
		}
		if ev.ToolName != "set_session_name" && ev.ToolName != "finish_response" && ev.ToolName != "enter_edit_mode" {
			if ap.opts.Verbose {
				ap.appendTranscript(ap.ui.ToolCall(ev.ToolName, ap.lastArgs, true))
			}
			// Replace the transient "Preparing toolcalls (N)" label with
			// what is actually executing, so a long/hung command reads
			// as running (with elapsed time), not stuck preparing.
			if label := components.ToolStatusLabel(ev.ToolName, ap.lastArgs); label != "" {
				ap.statusMsg = label
			}
			ap.toolStart = time.Now()
		}
	case "tool_output":
		if ev.ToolName == "run_command" && ap.cmdRunning {
			ap.cmdLiveActive = true
			ap.cmdLiveBuf.WriteString(ev.Content)
			// Keep the live buffer bounded so long commands stay fast.
			if ap.cmdLiveBuf.Len() > 32*1024 {
				tail := ap.cmdLiveBuf.String()
				ap.cmdLiveBuf.Reset()
				ap.cmdLiveBuf.WriteString(tail[len(tail)-16*1024:])
			}
		}
	case "tool_result":
		if ev.ToolName == "run_command" {
			ap.cmdRunning = false
			ap.cmdLiveActive = false
			ap.cmdLiveBuf.Reset()
			ap.cmdLiveCmd = ""
		}
		args := ap.lastArgs
		if ev.ToolCall != nil && ev.ToolCall.ID != "" {
			if a, ok := ap.pendingArgs[ev.ToolCall.ID]; ok {
				args = a
				delete(ap.pendingArgs, ev.ToolCall.ID)
			}
		}
		// Fit diffs to the real terminal width and live Ctrl+O state.
		w, _ := ap.sv.Screen.Size()
		ap.appendTranscript(components.FormatToolResultView(ev.ToolName, args, ev.ToolResult, ap.opts.Verbose, ap.expanded, ap.theme, w))
		if ev.ToolName == "run_command" && strings.Contains(ev.ToolResult, `"status": "backgrounded"`) {
			var bg struct {
				TaskID string `json:"task_id"`
			}
			if json.Unmarshal([]byte(ev.ToolResult), &bg) == nil && bg.TaskID != "" {
				ap.appendTranscript("\x00BG:" + bg.TaskID + "\x00\n")
			}
		}
		if ev.ToolName != "set_session_name" && ev.ToolName != "finish_response" && ev.ToolName != "enter_edit_mode" && ap.toolCount > 0 {
			ap.toolCount--
		}
		ap.toolStart = time.Time{}
		if ap.toolCount <= 0 {
			ap.statusMsg = ""
		} else {
			ap.statusMsg = fmt.Sprintf("Preparing toolcalls (%d)", ap.toolCount)
		}
	case "assistant":
		ap.streaming = false
		ap.streamBuf.Reset()
		if ap.markdownEnabled() {
			w, _ := ap.sv.Screen.Size()
			ap.appendTranscript(fmt.Sprintf("\n%s\n\n", ap.ui.MarkdownWidthThemed(ev.Content, w, ap.theme)))
		} else {
			ap.appendTranscript(fmt.Sprintf("\n%s\n\n", ev.Content))
		}
	case "task_done":
		ap.appendTranscript(fmt.Sprintf("  %s·%s Task %s%s%s %s\n", ap.theme.Dim, reset, ap.theme.Accent, ev.ToolName, reset, ev.ToolResult))
	case "retry":
		ap.appendTranscript(fmt.Sprintf("%s%s: %s%s\n", dim, ev.Content, ev.Error, reset))
		ap.statusMsg = ev.Content
		ap.toolStart = time.Time{}
	case "error":
		ap.streaming = false
		ap.streamBuf.Reset()
		ap.reasoningActive = false
		ap.reasoningBuf.Reset()
		ap.compactionActive = false
		ap.compactionBuf.Reset()
		ap.cmdLiveActive = false
		ap.cmdLiveBuf.Reset()
		ap.appendTranscript(fmt.Sprintf("\n%serror: %s%s\n\n", dim, ev.Error, reset))
	}
}

// drawFingerprint identifies everything that can change what's on
// screen; identical consecutive fingerprints let draw() skip the frame.
func (ap *app) drawFingerprint(w, h int, transcript string) string {
	fh := fnv.New64a()
	_, _ = fh.Write([]byte(transcript))
	_, _ = fh.Write([]byte(ap.streamBuf.String()))
	if ap.reasoningActive {
		_, _ = fh.Write([]byte(ap.reasoningBuf.String()))
	}
	if ap.compactionActive {
		_, _ = fh.Write([]byte(ap.compactionBuf.String()))
	}
	if ap.cmdLiveActive {
		_, _ = fh.Write([]byte(ap.cmdLiveBuf.String()))
	}
	return fmt.Sprintf("%#v|%d|%d|%x|%s|%s|%d|%d|%d|%d|%d|%t|%t|%t|%t|%d|%s|%s|%d|%s|%d|%t|%s|%t",
		ap.theme, w, h, fh.Sum64(), string(ap.buf), ap.sessionID,
		ap.cursor, ap.histIdx, ap.cmdSel, ap.spinFrame, ap.spinTick,
		ap.running, ap.ctrlCHint, ap.escHint, ap.expanded,
		ap.sv.ScrollOffset, ap.sv.SelectionKey(), ap.statusMsg,
		ap.toolCount, ap.activeGoal, ap.usageUsed, ap.pasting, ap.cmdLiveCmd, ap.fetching)
}

func (ap *app) draw() {
	w, h := ap.sv.Screen.Size()
	if w < 1 {
		w = 80
	}
	if ap.lastW != 0 && (w != ap.lastW || h != ap.lastH) {
		ap.recompose()
	}
	ap.lastW, ap.lastH = w, h

	// Skip the frame entirely when nothing visible changed (e.g.
	// mouse-motion storms from touch drags, or a spinner tick that
	// lands on the same frame as a just-handled event). Rebuilding
	// the transcript + re-parsing every wrapped line per frame is
	// the main source of touch/key lag on mobile.
	transcriptStr := ap.transcript.String()
	drawKey := ap.drawFingerprint(w, h, transcriptStr)
	if drawKey != "" && drawKey == ap.lastDrawKey {
		return
	}
	ap.lastDrawKey = drawKey

	a := ap.opts.Agent
	info := []string{
		"",
		fmt.Sprintf("%s%s%s", ap.theme.Bold, ap.activeProvName, reset),
		fmt.Sprintf("%s%s%s", ap.theme.Dim, a.Model(), reset),
		fmt.Sprintf("%s%s · %s%s", ap.theme.Dim,
			plural(len(a.Registry().Targets()), "target", "targets"),
			plural(len(a.Registry().Tools()), "tool", "tools"), reset),
		fmt.Sprintf("%sType / for commands%s", ap.theme.Dim, reset),
	}
	header := components.RenderBanner(ap.theme, w, info)

	transcript := header + transcriptStr
	if ap.reasoningActive && ap.reasoningBuf.Len() > 0 {
		secs := int(time.Since(ap.reasoningStart).Seconds())
		transcript += ap.formatReasoningBlock(ap.reasoningBuf.String(), secs, ap.expanded, w, true)
	}
	if ap.compactionActive && ap.compactionBuf.Len() > 0 {
		// Live-streamed compaction summary (final block lands in the
		// transcript on the "compaction" event, markdown-rendered).
		transcript += "\n" + ap.compactionBlockString(ap.compactionBuf.String(), w, false) + "\n"
	}
	if ap.cmdLiveActive && ap.cmdLiveBuf.Len() > 0 {
		transcript += ap.formatLiveTTY(ap.cmdLiveBuf.String(), w)
	}
	transcript = ap.resolveBackgroundMarkers(transcript, w)
	if ap.streaming && ap.streamBuf.Len() > 0 {
		if ap.markdownEnabled() {
			// Cache the glamour render of the streaming buffer:
			// spinner ticks re-enter draw() far more often than new
			// tokens arrive, and re-rendering the whole partial
			// reply each time is O(n^2) over a long stream.
			streamText := ap.streamBuf.String()
			cacheKey := fmt.Sprintf("%#v|%d|%s", ap.theme, w, streamText)
			if ap.streamRenderKey != cacheKey {
				ap.streamRenderVal = ap.ui.MarkdownWidthThemed(streamText, w, ap.theme)
				ap.streamRenderKey = cacheKey
			}
			transcript += "\n" + ap.streamRenderVal
		} else {
			transcript += "\n" + ap.streamBuf.String()
		}
	}

	var promptRows [][]components.StyledCell
	var extraRows [][]components.StyledCell
	addExtra := func(line string) {
		extraRows = append(extraRows, components.ParseANSILine(line, ap.sv.BaseStyle))
	}

	curRow, curCol := 0, 2
	if ap.running {
		label := ap.statusMsg
		if label == "" {
			if ap.activeGoal != "" {
				label = ap.activeGoal
			} else {
				label = playfulStatuses[(ap.spinTick/20)%len(playfulStatuses)]
			}
		}
		if !ap.toolStart.IsZero() {
			label += fmt.Sprintf(" · %ds", int(time.Since(ap.toolStart).Seconds()))
		}
		if ap.spinnerEnabled() {
			maxLabel := w - 3
			if maxLabel < 10 {
				maxLabel = 10
			}
			rs := []rune(label)
			if len(rs) > maxLabel {
				label = string(rs[:maxLabel-1]) + "…"
			}
			promptRows = [][]components.StyledCell{
				components.ParseANSILine(fmt.Sprintf("%s %s", ap.theme.Gradient(brailleFrames[ap.spinFrame%len(brailleFrames)]), ap.theme.Dim+label+reset), ap.sv.BaseStyle),
			}
		} else {
			promptRows = [][]components.StyledCell{
				components.ParseANSILine(ap.theme.Dim+label+reset, ap.sv.BaseStyle),
			}
		}
		if ap.ctrlCHint {
			addExtra(fmt.Sprintf("%s(Ctrl + C to exit)%s", dim, reset))
		} else if ap.escHint {
			addExtra(fmt.Sprintf("%s(Esc to cancel)%s", dim, reset))
		}
		// Quick-menus must also render while running — the HIL
		// outside-write approval menu only ever appears mid-run, and
		// without this it was set/consuming keys but invisible, leaving
		// the agent blocked on a prompt the user could not see.
		if ap.activeQuick != nil && ap.activeQuick.Position() == components.QuickMenuAbove {
			rows := make([][]components.StyledCell, 0, len(promptRows)+4)
			for _, qline := range ap.activeQuick.Render(ap.theme, w) {
				rows = append(rows, components.ParseANSILine(qline, ap.sv.BaseStyle))
			}
			promptRows = append(rows, promptRows...)
		}
		if ap.activeQuick != nil && ap.activeQuick.Position() == components.QuickMenuBelow {
			for _, qline := range ap.activeQuick.Render(ap.theme, w) {
				addExtra(qline)
			}
		}
		ap.sv.Screen.HideCursor()
	} else {
		// Collapse tall pasted drafts into a highlighted chip, keeping the
		// trailing line visible so the user can keep typing after a paste.
		const maxPromptLines = 6
		rawBuf := string(ap.buf)
		bufLines := strings.Count(rawBuf, "\n") + 1
		var innerRows [][]components.StyledCell
		if len(ap.buf) == 0 {
			placeholder := fmt.Sprintf("%s>%s %sGive a task%s", ap.theme.Bold, reset, ap.theme.Dim, reset)
			innerRows = [][]components.StyledCell{
				components.ParseANSILine(placeholder, ap.sv.BaseStyle),
			}
			curRow = 1
			curCol = 2
		} else if ap.pasteEnd > 0 && ap.pasteEnd <= len(ap.buf) {
			pastedLines := strings.Count(string(ap.buf[:ap.pasteEnd]), "\n") + 1
			trailing := string(ap.buf[ap.pasteEnd:])
			chipBg := "\033[48;2;46;46;56m"
			chip := fmt.Sprintf("%s%s[~Pasted %d lines]%s", chipBg, ap.theme.Accent, pastedLines, reset)
			line := fmt.Sprintf("%s>%s %s %s", ap.theme.Bold, reset, chip, trailing)
			allCells := components.ParseANSILine(line, ap.sv.BaseStyle)
			for i := 0; i < len(allCells); i += w {
				end := i + w
				if end > len(allCells) {
					end = len(allCells)
				}
				innerRows = append(innerRows, allCells[i:end])
			}
			if len(innerRows) == 0 {
				innerRows = [][]components.StyledCell{nil}
			}
			totalLen := len(allCells)
			curRow = 1 + (totalLen / w)
			curCol = totalLen % w
			if curCol >= w {
				curCol = w - 1
			}
		} else if bufLines > maxPromptLines {
			chipBg := "\033[48;2;46;46;56m"
			chip := fmt.Sprintf("%s%s[~Pasted %d lines]%s", chipBg, ap.theme.Accent, bufLines, reset)
			line := fmt.Sprintf("%s>%s %s ", ap.theme.Bold, reset, chip)
			allCells := components.ParseANSILine(line, ap.sv.BaseStyle)
			innerRows = [][]components.StyledCell{allCells}
			curRow = 1
			curCol = len(allCells)
			if curCol >= w {
				curCol = w - 1
			}
		} else {
			// Wrap prompt character-by-character so cursor coordinates always match exactly.
			promptText := "> " + rawBuf
			var curLine []components.StyledCell
			baseRunes := []rune(promptText)
			for idx, r := range baseRunes {
				if r == '\n' {
					innerRows = append(innerRows, curLine)
					curLine = nil
					continue
				}
				st := ap.sv.BaseStyle
				if idx < 2 {
					st = st.Bold(true)
				}
				curLine = append(curLine, components.StyledCell{R: r, Style: st})
				if len(curLine) >= w {
					innerRows = append(innerRows, curLine)
					curLine = nil
				}
			}
			innerRows = append(innerRows, curLine)

			// Compute cursor row/col across newlines and exact wrapping (+1 for top rule)
			curRow = 1
			curCol = 2
			for i := 0; i < ap.cursor && i < len(ap.buf); i++ {
				if ap.buf[i] == '\n' {
					curRow++
					curCol = 0
				} else {
					curCol++
					if curCol >= w {
						curRow++
						curCol = 0
					}
				}
			}
		}

		if ap.activeQuick != nil && ap.activeQuick.Position() == components.QuickMenuAbove {
			for _, qline := range ap.activeQuick.Render(ap.theme, w) {
				promptRows = append(promptRows, components.ParseANSILine(qline, ap.sv.BaseStyle))
			}
		}

		// Frame the prompt between two thin gradient horizontal rules
		rule := components.ParseANSILine(ap.theme.Gradient(strings.Repeat("─", w)), ap.sv.BaseStyle)
		promptRows = make([][]components.StyledCell, len(promptRows), len(promptRows)+len(innerRows)+2)
		promptRows = append(promptRows, rule)
		promptRows = append(promptRows, innerRows...)
		promptRows = append(promptRows, rule)

		if ap.activeQuick != nil && ap.activeQuick.Position() == components.QuickMenuBelow {
			for _, qline := range ap.activeQuick.Render(ap.theme, w) {
				addExtra(qline)
			}
		}

		if ap.ctrlCHint {
			addExtra(fmt.Sprintf("%s(Ctrl + C to exit)%s", dim, reset))
		} else if ap.escHint {
			addExtra(fmt.Sprintf("%s(Esc to cancel)%s", dim, reset))
		} else if ap.fetching {
			addExtra(fmt.Sprintf("%s %sfetching models… (Esc to cancel)%s", ap.theme.Gradient(brailleFrames[ap.spinFrame%len(brailleFrames)]), dim, reset))
		} else if matches := filterCommands(string(ap.buf)); len(matches) > 0 {
			if ap.cmdSel >= len(matches) {
				ap.cmdSel = len(matches) - 1
			}
			if ap.cmdSel < 0 {
				ap.cmdSel = 0
			}
			const maxVisible = 4
			start := 0
			if ap.cmdSel >= maxVisible {
				start = ap.cmdSel - maxVisible + 1
			}
			end := start + maxVisible
			if end > len(matches) {
				end = len(matches)
			}
			for i := start; i < end; i++ {
				c := matches[i]
				if i == ap.cmdSel {
					addExtra(fmt.Sprintf(" > %s%s%s %s%s%s", bold, c.name, reset, dim, c.desc, reset))
				} else {
					addExtra(fmt.Sprintf(" - %s%s %s%s", dim, c.name, c.desc, reset))
				}
			}
			if rem := len(matches) - end; rem > 0 {
				addExtra(fmt.Sprintf(" %s(%d more commands ...)%s", dim, rem, reset))
			}
		}
	}

	// Status line under the chatbox: active-context usage, right-aligned.
	// Counts the compacted (active) transcript, or the main transcript
	// when never compacted.
	used, limit, ratio := ap.contextUsage()
	addExtra(statusLine(ap.theme, w, used, limit, ratio))

	ap.sv.Render(transcript, promptRows, extraRows, curRow, curCol)
	if ap.running {
		ap.sv.Screen.HideCursor()
		ap.sv.Screen.Show()
	}
}

func isCtrlC(e *tcell.EventKey) bool {
	if e.Modifiers()&tcell.ModShift != 0 {
		return false
	}
	if e.Key() == tcell.KeyCtrlC {
		return true
	}
	if e.Key() == tcell.KeyRune && e.Modifiers()&tcell.ModCtrl != 0 && (e.Rune() == 'c' || e.Rune() == 'C') {
		return true
	}
	return false
}

// hintWindow is how long a first Ctrl+C/Esc "press again to confirm"
// hint stays armed. Without expiry, a lone Ctrl+C now and another one
// minutes later (meaning to be a first press) exits/cancels suddenly.
const hintWindow = 2 * time.Second

func (ap *app) handleKey(e *tcell.EventKey, agentEvents chan<- agentEvMsg, agentDone chan<- error) bool {
	if ap.activeQuick != nil {
		if consumed, done := ap.activeQuick.HandleKey(e); consumed {
			if done {
				ap.activeQuick = nil
			}
			return false
		}
	}
	if isCtrlC(e) {
		ap.escHint = false
		if ap.ctrlCHint && time.Since(ap.ctrlCAt) < hintWindow {
			if ap.runCancel != nil {
				ap.runCancel()
			}
			return true
		}
		ap.ctrlCHint = true
		ap.ctrlCAt = time.Now()
		return false
	}
	ap.ctrlCHint = false
	if e.Key() != tcell.KeyEscape {
		ap.escHint = false
	}

	switch e.Key() {

	case tcell.KeyPgUp:
		ap.sv.ScrollUp(10)
		return false

	case tcell.KeyPgDn:
		ap.sv.ScrollDown(10)
		return false

	case tcell.KeyCtrlL:
		ap.recompose()
		ap.sv.Screen.Sync()
		return false

	case tcell.KeyCtrlO:
		ap.expanded = !ap.expanded
		ap.recompose()
		ap.sv.Screen.Sync()
		return false

	case tcell.KeyHome:
		ap.cursor = 0
		return false

	case tcell.KeyEnd:
		ap.cursor = len(ap.buf)
		return false

	case tcell.KeyCtrlA:
		ap.cursor = 0
		return false

	case tcell.KeyCtrlU:
		ap.buf = ap.buf[ap.cursor:]
		ap.cursor = 0
		ap.cmdSel = 0
		return false

	case tcell.KeyCtrlK:
		ap.buf = ap.buf[:ap.cursor]
		ap.cmdSel = 0
		return false

	case tcell.KeyCtrlW:
		i := ap.cursor
		for i > 0 && ap.buf[i-1] == ' ' {
			i--
		}
		for i > 0 && ap.buf[i-1] != ' ' && ap.buf[i-1] != '\n' {
			i--
		}
		ap.buf = append(ap.buf[:i], ap.buf[ap.cursor:]...)
		ap.cursor = i
		ap.cmdSel = 0
		return false

	case tcell.KeyCtrlE:
		if ap.running {
			return false
		}
		ap.withSuspended(func() {
			edited, err := components.OpenEditor(string(ap.buf))
			if err == nil {
				ap.buf = []rune(edited)
				ap.cursor = len(ap.buf)
				ap.cmdSel = 0
			}
		})
		return false

	case tcell.KeyTab:
		matches := filterCommands(string(ap.buf))
		if len(matches) > 0 && ap.cmdSel < len(matches) {
			ap.buf = []rune(matches[ap.cmdSel].name)
			ap.cursor = len(ap.buf)
			ap.cmdSel = 0
		}
		return false

	case tcell.KeyEscape:
		if ap.fetching {
			if ap.fetchCancel != nil {
				ap.fetchCancel()
			}
			ap.fetchGen++ // invalidate the in-flight result
			ap.fetching = false
			ap.fetchCancel = nil
			ap.statusMsg = ""
			ap.appendTranscript(fmt.Sprintf("%sfetch cancelled%s\n", dim, reset))
			return false
		}
		if ap.running {
			if ap.escHint && time.Since(ap.escAt) < hintWindow {
				ap.escHint = false
				if ap.runCancel != nil {
					ap.runCancel()
				}
			} else {
				ap.escHint = true
				ap.escAt = time.Now()
			}
			return false
		}
		ap.sv.ClearSelection()
		ap.buf = nil
		ap.cursor = 0
		ap.cmdSel = 0
		return false

	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if ap.cursor > 0 {
			ap.buf = append(ap.buf[:ap.cursor-1], ap.buf[ap.cursor:]...)
			ap.cursor--
			ap.cmdSel = 0
		}
		return false

	case tcell.KeyDelete:
		if ap.cursor < len(ap.buf) {
			ap.buf = append(ap.buf[:ap.cursor], ap.buf[ap.cursor+1:]...)
		}
		return false

	case tcell.KeyLeft:
		if ap.cursor > 0 {
			ap.cursor--
		}
		return false

	case tcell.KeyRight:
		if ap.cursor < len(ap.buf) {
			ap.cursor++
		}
		return false

	case tcell.KeyUp:
		matches := filterCommands(string(ap.buf))
		if len(matches) > 0 {
			if ap.cmdSel > 0 {
				ap.cmdSel--
			}
			return false
		}
		if ap.histIdx > 0 {
			if ap.histIdx == len(ap.history) {
				ap.draft = append([]rune(nil), ap.buf...)
			}
			ap.histIdx--
			ap.buf = []rune(ap.history[ap.histIdx])
			ap.cursor = len(ap.buf)
		}
		return false

	case tcell.KeyDown:
		matches := filterCommands(string(ap.buf))
		if len(matches) > 0 {
			if ap.cmdSel < len(matches)-1 {
				ap.cmdSel++
			}
			return false
		}
		if ap.histIdx < len(ap.history) {
			ap.histIdx++
			if ap.histIdx == len(ap.history) {
				ap.buf = append([]rune(nil), ap.draft...)
			} else {
				ap.buf = []rune(ap.history[ap.histIdx])
			}
			ap.cursor = len(ap.buf)
		}
		return false

	case tcell.KeyCtrlJ:
		ap.buf = append(ap.buf[:ap.cursor], append([]rune{'\n'}, ap.buf[ap.cursor:]...)...)
		ap.cursor++
		ap.cmdSel = 0
		return false

	case tcell.KeyEnter:
		if ap.pasting || e.Modifiers()&tcell.ModAlt != 0 {
			ap.buf = append(ap.buf[:ap.cursor], append([]rune{'\n'}, ap.buf[ap.cursor:]...)...)
			ap.cursor++
			ap.cmdSel = 0
			return false
		}
		if ap.running {
			return false
		}
		val := string(ap.buf)
		matches := filterCommands(val)
		if len(matches) > 0 && ap.cmdSel < len(matches) {
			val = matches[ap.cmdSel].name
		}
		val = strings.TrimSpace(val)
		if val == "" {
			return false
		}
		ap.buf = nil
		ap.cursor = 0
		ap.cmdSel = 0
		if len(ap.history) == 0 || ap.history[len(ap.history)-1] != val {
			ap.history = append(ap.history, val)
		}
		ap.histIdx = len(ap.history)
		ap.sv.ScrollReset()

		if strings.HasPrefix(val, "/") {
			return ap.handleSlash(val, agentEvents, agentDone)
		}

		ap.appendTranscript(ap.formatUserBlock(val))
		ap.running = true
		ap.toolCount = 0
		ap.statusMsg = ""
		ap.toolStart = time.Time{}
		runCtx, runCancel := context.WithCancel(ap.ctx)
		ap.runCancel = runCancel
		imgs := ap.pendingImages
		ap.pendingImages = nil
		go func(prompt string, attached []llm.ImagePart) {
			defer runCancel()
			var err error
			if ap.remote != nil {
				// Daemon-client mode: the agent loop runs on the
				// daemon; this TUI only renders streamed events.
				_, err = ap.remote.chatStream(runCtx, ap.sessionID, prompt, attached, func(ev agent.Event) {
					agentEvents <- agentEvMsg{ev: ev}
				})
			} else {
				_, err = ap.opts.Agent.RunWithImages(runCtx, ap.sessionID, prompt, attached, func(ev agent.Event) {
					agentEvents <- agentEvMsg{ev: ev}
				})
			}
			agentDone <- err
		}(val, imgs)
		return false

	case tcell.KeyRune:
		r := e.Rune()
		if e.Modifiers()&tcell.ModAlt != 0 && (r == 'm' || r == 'M' || r == '\r' || r == '\n') {
			ap.buf = append(ap.buf[:ap.cursor], append([]rune{'\n'}, ap.buf[ap.cursor:]...)...)
			ap.cursor++
			ap.cmdSel = 0
			return false
		}
		ap.buf = append(ap.buf[:ap.cursor], append([]rune{r}, ap.buf[ap.cursor:]...)...)
		ap.cursor++
		ap.cmdSel = 0
		return false
	}
	return false
}

func (ap *app) withSuspended(fn func()) {
	_ = ap.sv.Screen.Suspend()
	defer func() {
		_ = ap.sv.Screen.Resume()
		ap.sv.Screen.EnableMouse()
		ap.sv.Screen.Sync()
	}()
	fn()
}

func (ap *app) handleSlash(cmd string, agentEvents chan<- agentEvMsg, agentDone chan<- error) bool {
	a := ap.opts.Agent
	switch cmd {
	case "/exit", "/quit":
		return true
	case "/help":
		for _, c := range commands {
			ap.appendTranscript(fmt.Sprintf("  %s%-10s%s %s%s%s\n", bold, c.name, reset, dim, c.desc, reset))
		}
		ap.appendTranscript("\n")
	case "/targets":
		if ap.remote != nil {
			ap.startInfoFetch()
			return false
		}
		for _, t := range a.Registry().Targets() {
			ap.appendTranscript(fmt.Sprintf("  %s[%s]%s %s (%d tools)\n", dim, t.Kind(), reset, t.Name(), len(t.Tools())))
		}
		ap.appendTranscript("\n")
	case "/tools":
		if ap.remote != nil {
			ap.startInfoFetch()
			return false
		}
		for _, t := range a.Registry().Tools() {
			ap.appendTranscript(fmt.Sprintf("  %s%s%s — %s\n", bold, t.Name, reset, t.Description))
		}
		ap.appendTranscript("\n")
	case "/reasoning":
		ap.editReasoning()
		ap.recompose()
		ap.sv.Screen.Sync()
		return false
	case "/vision":
		ap.editVision()
		return false
	case "/compact":
		ap.startCompaction(agentEvents, agentDone)
	case "/settings":
		before := make(map[string]any, len(ap.settingsVals))
		for k, v := range ap.settingsVals {
			before[k] = v
		}
		components.TcellOpenSettings(ap.sv.Screen, ap.ui, ap.settingsVals)
		ap.applySettings()
		if ap.remote != nil {
			// Push changed values to the daemon (the settings
			// browser itself edits the local cache map; the daemon
			// is the applier of record in remote mode).
			changed := map[string]any{}
			for k, v := range ap.settingsVals {
				if before[k] != v {
					changed[k] = v
				}
			}
			if len(changed) > 0 {
				go func(vals map[string]any) {
					ctx, cancel := context.WithTimeout(ap.ctx, 15*time.Second)
					defer cancel()
					_ = ap.remote.postSettings(ctx, vals)
				}(changed)
			}
		}
		ap.recompose()
		ap.sv.Screen.Sync()
	case "/models":
		ap.pickModel()
		ap.recompose()
		ap.sv.Screen.Sync()
	case "/provider":
		ap.pickProvider()
		ap.recompose()
		ap.sv.Screen.Sync()
	case "/sessions":
		if ap.remote != nil {
			ap.startSessionsFetch()
			return false
		}
		if ap.opts.Store == nil {
			ap.appendTranscript(fmt.Sprintf("%ssession store unavailable%s\n\n", dim, reset))
			return false
		}
		sessions, err := ap.opts.Store.List()
		if err != nil || len(sessions) == 0 {
			ap.appendTranscript(fmt.Sprintf("%sno saved sessions for this directory%s\n\n", dim, reset))
			return false
		}
		ap.showSessionsPicker(sessions)
	}
	return false
}

// startFetchModels begins an off-loop model fetch. With a server
// URL configured the fetch (and provider creation, for the add-new
// flow) runs on the saki serve daemon over HTTP; otherwise it calls
// config.FetchOpenAIModels in a goroutine. Either way the UI event
// loop stays responsive and Esc cancels via fetchCancel.
func (ap *app) startFetchModels(provName, baseURL, apiKey string, add *pendingAddProvider) {
	if ap.fetching {
		return
	}
	ap.fetchGen++
	gen := ap.fetchGen
	ctx, cancel := context.WithTimeout(ap.ctx, 90*time.Second)
	ap.fetching = true
	ap.fetchCancel = cancel
	serverURL := strings.TrimSpace(ap.opts.ServerURL)
	go func() {
		defer cancel()
		var fetched []string
		var err error
		if serverURL != "" {
			if add != nil {
				cp := *add
				cp.base, cp.key = baseURL, apiKey
				_ = createProviderViaServer(ctx, serverURL, &cp)
				fetched, err = fetchModelsViaServer(ctx, serverURL, "", baseURL, apiKey)
			} else {
				// Daemon looks the provider up itself (key never
				// leaves the daemon process).
				fetched, err = fetchModelsViaServer(ctx, serverURL, provName, "", "")
			}
		} else {
			fetched, err = config.FetchOpenAIModels(ctx, baseURL, apiKey)
		}
		select {
		case ap.asyncCh <- asyncResult{kind: asyncFetchModels, gen: gen, provName: provName, baseURL: baseURL, fetched: fetched, err: err, add: add}:
		case <-ap.ctx.Done():
		}
	}()
}

// startInitialFetch loads daemon state (models, settings, sessions
// for -c resume replay) in the background at TUI startup.
func (ap *app) startInitialFetch() {
	if ap.remote == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(ap.ctx, 20*time.Second)
		defer cancel()
		res := asyncResult{kind: asyncInitialState, gen: ap.fetchGen}
		if ms, err := ap.remote.modelsState(ctx); err == nil {
			res.modelsState = ms
		} else {
			res.err = err
		}
		if vals, err := ap.remote.settingsValues(ctx); err == nil {
			res.settings = vals
		}
		if sessions, err := ap.remote.listSessions(ctx); err == nil {
			res.sessions = sessions
		}
		select {
		case ap.asyncCh <- res:
		case <-ap.ctx.Done():
		}
	}()
}

// startSessionsFetch lists sessions on the daemon (off-loop).
func (ap *app) startSessionsFetch() {
	if ap.remote == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(ap.ctx, 30*time.Second)
		defer cancel()
		sessions, err := ap.remote.listSessions(ctx)
		select {
		case ap.asyncCh <- asyncResult{kind: asyncSessions, sessions: sessions, err: err}:
		case <-ap.ctx.Done():
		}
	}()
}

// startInfoFetch loads targets+tools from the daemon (off-loop) for
// the /targets and /tools transcript listings.
func (ap *app) startInfoFetch() {
	if ap.remote == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(ap.ctx, 30*time.Second)
		defer cancel()
		targets, tools, err := ap.remote.targetsAndTools(ctx)
		select {
		case ap.asyncCh <- asyncResult{kind: asyncInfo, targets: targets, tools: tools, err: err}:
		case <-ap.ctx.Done():
		}
	}()
}

func (ap *app) handleAsyncResult(res asyncResult) {
	if res.kind == asyncFetchModels && res.gen != ap.fetchGen {
		return // cancelled via Esc (or superseded)
	}
	if res.kind == asyncFetchModels {
		ap.fetching = false
		ap.fetchCancel = nil
	}
	if !ap.running && res.kind == asyncFetchModels {
		ap.statusMsg = ""
	}
	switch res.kind {
	case asyncFetchModels:
		if res.add != nil {
			ap.finishAddProvider(res)
			return
		}
		if res.err != nil {
			ap.appendTranscript(fmt.Sprintf("%serror fetching models from %s: %v%s\n\n", dim, res.baseURL, res.err, reset))
			return
		}
		ap.applyFetchedModels(res.provName, res.baseURL, res.fetched)
	case asyncInitialState:
		if res.err != nil && res.modelsState == nil {
			ap.appendTranscript(fmt.Sprintf("%sdaemon unreachable at %s: %v (using local cache)%s\n\n", dim, ap.opts.ServerURL, res.err, reset))
			return
		}
		if res.modelsState != nil {
			if len(res.modelsState.Models) > 0 {
				ap.opts.Models = res.modelsState.Models
			}
			if res.modelsState.Active != "" {
				ap.activeProvName = res.modelsState.Active
			}
		}
		for k, v := range res.settings {
			ap.settingsVals[k] = v
		}
		ap.applySettings()
		// -c resume replay from the daemon's session list.
		if ap.opts.SessionID != "" && ap.sessionID == ap.opts.SessionID {
			for _, sess := range res.sessions {
				if sess.ID == ap.opts.SessionID || strings.HasPrefix(sess.ID, ap.opts.SessionID) {
					ap.sessionID = sess.ID
					ap.transcript.Reset()
					ap.appendTranscript(fmt.Sprintf("%sresumed: %s%s\n\n", dim, sess.ID, reset))
					ap.replaySession(sess)
					break
				}
			}
		}
	case asyncSessions:
		if res.err != nil {
			ap.appendTranscript(fmt.Sprintf("%serror listing sessions: %v%s\n\n", dim, res.err, reset))
			return
		}
		ap.showSessionsPicker(res.sessions)
	case asyncInfo:
		if res.err != nil {
			ap.appendTranscript(fmt.Sprintf("%serror: %v%s\n\n", dim, res.err, reset))
			return
		}
		for _, t := range res.targets {
			ap.appendTranscript(fmt.Sprintf("  %s[%s]%s %s (%d tools)\n", dim, t.Kind, reset, t.Name, t.Tools))
		}
		ap.appendTranscript("\n")
		for _, t := range res.tools {
			ap.appendTranscript(fmt.Sprintf("  %s%s%s — %s\n", bold, t.Name, reset, t.Description))
		}
		ap.appendTranscript("\n")
	case asyncSetModel:
		if res.err != nil {
			ap.appendTranscript(fmt.Sprintf("%serror setting model: %v%s\n\n", dim, res.err, reset))
			return
		}
		if res.count > 0 {
			ap.appendTranscript(fmt.Sprintf("%ssaved %d model(s); active -> %s%s\n\n", dim, res.count, res.selModel, reset))
		} else {
			ap.appendTranscript(fmt.Sprintf("%smodel -> %s%s\n\n", dim, res.selModel, reset))
		}
	case asyncSwitchProvider:
		if res.err != nil {
			ap.appendTranscript(fmt.Sprintf("%serror switching provider: %v%s\n\n", dim, res.err, reset))
			return
		}
		ap.activeProvName = res.selProvider
		ap.appendTranscript(fmt.Sprintf("%sprovider -> %s%s\n", dim, res.selProvider, reset))
		if models := ap.opts.Models[res.selProvider]; len(models) > 0 {
			if mIdx := components.TcellPickOne(ap.sv.Screen, "Select model for "+res.selProvider, models); mIdx >= 0 {
				ap.remoteSetModel(models[mIdx], 0)
			}
		}
	}
}

// remoteSetModel asks the daemon to activate a model (async; the
// transcript confirmation lands in handleAsyncResult). count > 0
// means this also persisted a new enabled-models list.
func (ap *app) remoteSetModel(model string, count int) {
	if ap.remote == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(ap.ctx, 30*time.Second)
		defer cancel()
		err := ap.remote.setModel(ctx, model)
		select {
		case ap.asyncCh <- asyncResult{kind: asyncSetModel, selModel: model, count: count, err: err}:
		case <-ap.ctx.Done():
		}
	}()
}

// showSessionsPicker renders the /sessions picker from an already
// fetched session list (direct: local store; remote: daemon).
func (ap *app) showSessionsPicker(sessions []*agent.Session) {
	if len(sessions) == 0 {
		ap.appendTranscript(fmt.Sprintf("%sno saved sessions for this directory%s\n\n", dim, reset))
		return
	}
	labels := make([]string, len(sessions))
	for i, s := range sessions {
		name := s.Name
		if name == "" {
			name = s.ID
		}
		labels[i] = fmt.Sprintf("%-36s  %s", name, s.UpdatedAt.Local().Format("2006-01-02 15:04:05"))
	}
	idx := components.TcellPickOne(ap.sv.Screen, "Sessions (current directory)", labels)
	if idx >= 0 {
		resumed := sessions[idx]
		if ap.remote == nil {
			ap.opts.Agent.LoadSession(resumed)
		}
		ap.sessionID = resumed.ID
		ap.transcript.Reset()
		ap.appendTranscript(fmt.Sprintf("%sresumed: %s%s\n\n", dim, labels[idx], reset))
		ap.replaySession(resumed)
	}
	ap.sv.Screen.Sync()
}

// applyFetchedModels is the continuation of /models -> Manage/fetch:
// multi-select from the fetched list and persist the choice.
func (ap *app) applyFetchedModels(provName, baseURL string, fetched []string) {
	if len(fetched) == 0 {
		ap.appendTranscript(fmt.Sprintf("%sno models returned by %s%s\n\n", dim, baseURL, reset))
		return
	}
	a := ap.opts.Agent
	models := ap.opts.Models[provName]
	pre := make(map[string]bool, len(models))
	for _, m := range models {
		pre[m] = true
	}
	picked := components.TcellPickMany(ap.sv.Screen, "Select models", fetched, pre)
	if len(picked) > 0 {
		ap.opts.Models[provName] = picked
		if ap.remote != nil {
			// Daemon persists the list and activates the model.
			go func(models map[string][]string, model string, count int) {
				ctx, cancel := context.WithTimeout(ap.ctx, 30*time.Second)
				defer cancel()
				err := ap.remote.setModelsList(ctx, models)
				if err == nil {
					err = ap.remote.setModel(ctx, model)
				}
				select {
				case ap.asyncCh <- asyncResult{kind: asyncSetModel, selModel: model, count: count, err: err}:
				case <-ap.ctx.Done():
				}
			}(ap.opts.Models, picked[0], len(picked))
			return
		}
		_ = config.SaveModels(ap.opts.Models)
		a.SetModel(picked[0])
		_ = config.SaveState(config.State{Provider: provName, Model: picked[0]})
		ap.appendTranscript(fmt.Sprintf("%ssaved %d model(s); active -> %s%s\n\n", dim, len(picked), picked[0], reset))
	}
}

// finishAddProvider is the continuation of /provider -> + Add new
// after the asynchronous model fetch completes.
func (ap *app) finishAddProvider(res asyncResult) {
	add := res.add
	fetched := res.fetched
	if res.err != nil || len(fetched) == 0 {
		// Surface WHY auto-fetch failed (previously silent: the user
		// just landed on a manual-entry prompt with no explanation).
		if res.err != nil {
			ap.appendTranscript(fmt.Sprintf("%serror fetching models from %s: %v%s\n", dim, add.base, res.err, reset))
		} else {
			ap.appendTranscript(fmt.Sprintf("%sno models returned by %s%s\n", dim, add.base, reset))
		}
		raw, ok := components.TcellField(ap.sv.Screen, add.name+" (fetch failed — enter models manually)", "Models (comma-separated): ", "")
		if ok {
			for _, m := range strings.Split(raw, ",") {
				if m = strings.TrimSpace(m); m != "" {
					fetched = append(fetched, m)
				}
			}
		}
	} else if picked := components.TcellPickMany(ap.sv.Screen, "Select models", fetched, nil); len(picked) > 0 {
		fetched = picked
	}
	if len(fetched) > 0 {
		ap.opts.Models[add.name] = fetched
		_ = config.SaveModels(ap.opts.Models)
	}
	ap.activateProvider(add.name, add.contextTokens)
}

func (ap *app) pickModel() {
	a := ap.opts.Agent
	provName := ap.activeProvName
	models := ap.opts.Models[provName]
	_, isCustom := ap.customProviders[provName]
	if len(models) == 0 && !isCustom {
		ap.appendTranscript(fmt.Sprintf("%sno models configured for %s%s\n\n", dim, provName, reset))
		return
	}
	if isCustom {
		menu := append([]string{"+ Manage / fetch models"}, models...)
		idx := components.TcellPickOne(ap.sv.Screen, "Select model ("+provName+")", menu)
		if idx == 0 {
			cp := ap.customProviders[provName]
			// Async: the fetch runs off-loop (via the daemon when
			// ServerURL is set); applyFetchedModels continues here.
			ap.startFetchModels(provName, config.ExpandEnvVars(cp.BaseURL), config.ExpandEnvVars(cp.APIKey), nil)
			return
		} else if idx > 0 {
			if ap.remote != nil {
				ap.remoteSetModel(models[idx-1], 0)
				return
			}
			a.SetModel(models[idx-1])
			_ = config.SaveState(config.State{Provider: provName, Model: models[idx-1]})
			ap.appendTranscript(fmt.Sprintf("%smodel -> %s%s\n\n", dim, models[idx-1], reset))
		}
		return
	}
	idx := components.TcellPickOne(ap.sv.Screen, "Select model ("+provName+")", models)
	if idx >= 0 {
		if ap.remote != nil {
			ap.remoteSetModel(models[idx], 0)
			return
		}
		a.SetModel(models[idx])
		_ = config.SaveState(config.State{Provider: provName, Model: models[idx]})
		ap.appendTranscript(fmt.Sprintf("%smodel -> %s%s\n\n", dim, models[idx], reset))
	}
}

func (ap *app) pickProvider() {
	providers := make([]string, 0, len(ap.opts.Models))
	for p := range ap.opts.Models {
		providers = append(providers, p)
	}
	for p := range ap.customProviders {
		if _, ok := ap.opts.Models[p]; !ok {
			providers = append(providers, p)
		}
	}
	sort.Strings(providers)
	menu := append([]string{"+ Add new"}, providers...)
	idx := components.TcellPickOne(ap.sv.Screen, "Select provider", menu)
	if idx < 0 {
		return
	}

	var chosenProv string
	contextTokens := 0 // set only on the add-new path (context asked at setup)
	if idx == 0 {
		catalogLabels := make([]string, 0, len(config.ProviderCatalog)+1)
		catalogLabels = append(catalogLabels, "+ Custom (manual)")
		for _, p := range config.ProviderCatalog {
			catalogLabels = append(catalogLabels, fmt.Sprintf("%-34s [%s]", p.Name, p.Kind))
		}
		pIdx := components.TcellPickOne(ap.sv.Screen, "Add provider", catalogLabels)
		if pIdx < 0 {
			return
		}
		var name, base, kind string
		if pIdx == 0 {
			var ok bool
			name, ok = components.TcellField(ap.sv.Screen, "New provider", "Name     : ", "")
			if !ok {
				return
			}
			base, ok = components.TcellField(ap.sv.Screen, "New provider", "API Base : ", "")
			if !ok {
				return
			}
			k, ok := components.TcellField(ap.sv.Screen, "New provider", "Kind (openai/anthropic): ", "openai")
			if !ok {
				return
			}
			kind = strings.TrimSpace(k)
			if kind == "" {
				kind = "openai"
			}
		} else {
			preset := config.ProviderCatalog[pIdx-1]
			name, base, kind = preset.Name, preset.BaseURL, preset.Kind
		}
		keyHint := "{OPENAI_API_KEY}"
		if kind == "anthropic" {
			keyHint = "{ANTHROPIC_API_KEY}"
		} else if strings.Contains(strings.ToLower(name), "gemini") {
			keyHint = "{GEMINI_API_KEY}"
		}
		key, ok := components.TcellField(ap.sv.Screen, name, "API Key  : ", keyHint)
		if !ok {
			return
		}
		name, base, key = strings.TrimSpace(name), strings.TrimSpace(base), strings.TrimSpace(key)
		if name == "" || base == "" {
			return
		}
		ap.customProviders[name] = config.CustomProvider{Name: name, Kind: kind, BaseURL: base, APIKey: key}
		_ = config.SaveProviders(ap.customProviders)

		// Ask for the context window (drives auto-compaction at 85%).
		// Accepts 128K / 1M / 128000; Enter = 65K default; Esc skips
		// (no per-provider entry, falls back to global defaults).
		ctxTitle := name
		for {
			v, ok := components.TcellField(ap.sv.Screen, ctxTitle, "Context window (Enter = 65K): ", "128K / 1M / 128000")
			if !ok {
				break
			}
			v = strings.TrimSpace(v)
			if v == "" {
				contextTokens = config.DefaultContextTokens
				break
			}
			if n, perr := config.ParseContextSize(v); perr == nil {
				contextTokens = n
				break
			} else {
				ctxTitle = name + " — invalid size, try again"
			}
		}
		if contextTokens > 0 {
			_ = config.SetProviderContext(name, contextTokens)
		}

		// Fetch models off the UI thread; finishAddProvider
		// continues this flow when the result arrives.
		ap.startFetchModels(name, config.ExpandEnvVars(base), config.ExpandEnvVars(key),
			&pendingAddProvider{name: name, kind: kind, base: base, key: key, contextTokens: contextTokens})
		return
	} else {
		chosenProv = providers[idx-1]
	}

	ap.activateProvider(chosenProv, contextTokens)
}

// activateProvider switches the agent to the chosen provider/model
// (shared tail of the existing-provider and add-new paths).
func (ap *app) activateProvider(chosenProv string, contextTokens int) {
	if ap.remote != nil {
		// Daemon constructs the provider and hot-swaps its agent;
		// the continuation (transcript + model picker) runs in
		// handleAsyncResult on completion.
		models := ap.opts.Models[chosenProv]
		def := ""
		if len(models) > 0 {
			def = models[0]
		}
		if contextTokens > 0 {
			ap.appendTranscript(fmt.Sprintf("%scontext -> %d tokens (auto-compaction at 85%%)%s\n", dim, contextTokens, reset))
		}
		go func() {
			ctx, cancel := context.WithTimeout(ap.ctx, 30*time.Second)
			defer cancel()
			err := ap.remote.switchProvider(ctx, chosenProv, def)
			select {
			case ap.asyncCh <- asyncResult{kind: asyncSwitchProvider, selProvider: chosenProv, selModel: def, err: err}:
			case <-ap.ctx.Done():
			}
		}()
		return
	}
	a := ap.opts.Agent
	var newProv llm.Provider
	var err error
	if cp, ok := ap.customProviders[chosenProv]; ok {
		rk, rb := config.ExpandEnvVars(cp.APIKey), config.ExpandEnvVars(cp.BaseURL)
		if cp.Kind == "anthropic" {
			newProv = llm.NewAnthropicProvider(rk, rb)
		} else {
			newProv = llm.NewOpenAIProvider(rk, rb)
		}
	} else {
		apiKey := os.Getenv("SAKI_API_KEY")
		newProv, err = llm.NewProvider(chosenProv, apiKey, ap.opts.BaseURL)
		if err != nil {
			ap.appendTranscript(fmt.Sprintf("%serror: %v%s\n\n", dim, err, reset))
			return
		}
	}
	models := ap.opts.Models[chosenProv]
	defaultModel := ""
	if len(models) > 0 {
		defaultModel = models[0]
	}
	a.SetProvider(newProv, defaultModel)
	ap.activeProvName = chosenProv
	_ = config.SaveState(config.State{Provider: chosenProv, Model: defaultModel})
	ap.appendTranscript(fmt.Sprintf("%sprovider -> %s%s\n", dim, chosenProv, reset))
	if contextTokens > 0 {
		ap.appendTranscript(fmt.Sprintf("%scontext -> %d tokens (auto-compaction at 85%%)%s\n", dim, contextTokens, reset))
	}
	if len(models) > 0 {
		mIdx := components.TcellPickOne(ap.sv.Screen, "Select model for "+chosenProv, models)
		if mIdx >= 0 {
			a.SetModel(models[mIdx])
			_ = config.SaveState(config.State{Provider: chosenProv, Model: models[mIdx]})
			ap.appendTranscript(fmt.Sprintf("%smodel -> %s%s\n\n", dim, models[mIdx], reset))
		}
	}
}

// requestOutsideApproval implements target.OutsideWriteApprover: it hands
// the request to the UI loop (which shows the OutsideWriteQuickMenu under
// the chatbox) and blocks the agent goroutine until the human answers or
// the run is cancelled (deny-once on cancellation).
func (ap *app) requestOutsideApproval(ctx context.Context, absPath string) target.OutsideWriteDecision {
	resp := make(chan target.OutsideWriteDecision, 1)
	select {
	case ap.outsideAsks <- outsideAskRequest{path: absPath, resp: resp}:
	case <-ctx.Done():
		return target.DenyOutsideOnce
	case <-ap.ctx.Done():
		return target.DenyOutsideOnce
	}
	select {
	case dec := <-resp:
		return dec
	case <-ctx.Done():
		return target.DenyOutsideOnce
	case <-ap.ctx.Done():
		return target.DenyOutsideOnce
	}
}

// startCompaction runs a manual compaction in the background (the
// summarizer call can take seconds); completion arrives as a "compaction"
// (or error / compact_noop) agent event, and agentDone resets running state.
func (ap *app) startCompaction(agentEvents chan<- agentEvMsg, agentDone chan<- error) {
	if ap.running {
		ap.appendTranscript(fmt.Sprintf("%scompaction unavailable while a run is active — auto-compaction triggers at 85%% of context%s\n\n", dim, reset))
		return
	}
	sess := ap.opts.Agent.GetOrCreateSession(ap.sessionID)
	ap.running = true
	ap.statusMsg = "compacting"
	ap.streamBuf.Reset()
	ctx, cancel := context.WithCancel(ap.ctx)
	ap.runCancel = cancel
	go func() {
		defer cancel()
		did, err := ap.opts.Agent.Compact(ctx, sess, func(ev agent.Event) {
			agentEvents <- agentEvMsg{ev: ev}
		})
		switch {
		case err != nil:
			agentEvents <- agentEvMsg{ev: agent.Event{Type: "error", Error: "compaction: " + err.Error()}}
		case !did:
			used, limit, ratio := ap.opts.Agent.ContextUsage(sess)
			agentEvents <- agentEvMsg{ev: agent.Event{Type: "compact_noop", Content: fmt.Sprintf("nothing to compact yet — using ~%d of %d tokens (%.0f%%; auto-compaction at 85%%)", used, limit, ratio*100)}}
		}
		agentDone <- err
	}()
}

func (ap *app) editVision() {
	cfg, _ := config.LoadCapabilities()
	model := ap.opts.Agent.Model()
	ap.activeQuick = &components.VisionQuickMenu{
		Pos:     components.QuickMenuBelow,
		Model:   model,
		Enabled: cfg.IsMultimodal(model),
		OnAction: func(action string, q *components.VisionQuickMenu) {
			if action == "save" {
				cfg.Models[model] = config.ModelCapability{Multimodal: q.Enabled}
				_ = config.SaveCapabilities(cfg)
				status := "off"
				if q.Enabled {
					status = "on"
				}
				ap.appendTranscript(fmt.Sprintf("%svision -> %s (%s)%s\n\n", dim, status, model, reset))
			}
		},
	}
}

func (ap *app) attachImage(path string) {
	if path == "" {
		raw, ok := components.TcellField(ap.sv.Screen, "Attach image", "Path: ", "")
		if !ok {
			return
		}
		path = strings.TrimSpace(raw)
	}
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		ap.appendTranscript(fmt.Sprintf("%serror: %v%s\n\n", dim, err, reset))
		return
	}
	ext := strings.ToLower(filepath.Ext(path))
	mime := "image/png"
	switch ext {
	case ".jpg", ".jpeg":
		mime = "image/jpeg"
	case ".webp":
		mime = "image/webp"
	case ".gif":
		mime = "image/gif"
	}
	name := filepath.Base(path)
	ap.pendingImages = append(ap.pendingImages, llm.ImagePart{
		MIMEType: mime,
		Data:     base64.StdEncoding.EncodeToString(data),
		Name:     name,
	})
	ap.appendTranscript(fmt.Sprintf("  %s·%s Attached image %s%s%s\n", ap.theme.Dim, reset, ap.theme.Accent, name, reset))
}

func (ap *app) editReasoning() {
	cfg, _ := config.LoadReasoningConfig()
	model := ap.opts.Agent.Model()
	prov := ap.activeProvName
	isModel := true

	var build func() *components.ReasoningQuickMenu
	build = func() *components.ReasoningQuickMenu {
		var key, scopeLabel string
		var rule config.ReasoningRule
		if isModel {
			key = model
			scopeLabel = "model: " + model
			rule = cfg.Models[key]
		} else {
			key = prov
			scopeLabel = "provider: " + prov
			rule = cfg.Providers[key]
		}
		levels := rule.EffectiveLevels()
		idx := 0
		for i, lv := range levels {
			if lv == rule.Effort {
				idx = i
				break
			}
		}
		return &components.ReasoningQuickMenu{
			Pos:        components.QuickMenuBelow,
			ScopeLabel: scopeLabel,
			Enabled:    rule.Enabled,
			Levels:     append([]string(nil), levels...),
			Index:      idx,
			OnAction: func(action string, q *components.ReasoningQuickMenu) {
				switch action {
				case "scope":
					isModel = !isModel
					ap.activeQuick = build()
				case "save":
					rule.Enabled = q.Enabled
					rule.Levels = q.Levels
					if q.Enabled {
						rule.Effort = q.Levels[q.Index]
					} else {
						rule.Effort = ""
					}
					if isModel {
						cfg.Models[key] = rule
					} else {
						cfg.Providers[key] = rule
					}
					_ = config.SaveReasoningConfig(cfg)
					if eff, _, enabled := cfg.Resolve(prov, model); enabled && eff != "" {
						ap.opts.Agent.SetReasoningEffort(eff)
						ap.appendTranscript(fmt.Sprintf("%sreasoning -> %s%s\n\n", dim, eff, reset))
					} else {
						ap.opts.Agent.SetReasoningEffort("")
						ap.appendTranscript(fmt.Sprintf("%sreasoning -> default%s\n\n", dim, reset))
					}
				}
			},
		}
	}
	ap.activeQuick = build()
}

func (ap *app) recompose() {
	sess := ap.opts.Agent.GetOrCreateSession(ap.sessionID)
	if len(sess.Messages) <= 1 {
		return
	}
	ap.transcript.Reset()
	ap.replaySession(sess)
}

func (ap *app) replaySession(sess *agent.Session) {
	toolResults := make(map[string]string)
	for _, m := range sess.Messages {
		if m.Role == llm.RoleTool && m.ToolCallID != "" {
			toolResults[m.ToolCallID] = m.Content
		}
	}
	compactionShown := sess.Compaction == nil
	compactionW, _ := ap.sv.Screen.Size()
	for i, m := range sess.Messages {
		if !compactionShown && i >= sess.Compaction.FromIndex {
			ap.appendTranscript(ap.compactionBlockString(sess.Compaction.Summary, compactionW, true) + "\n\n")
			compactionShown = true
		}
		switch m.Role {
		case llm.RoleUser:
			if strings.HasPrefix(strings.TrimSpace(m.Content), "<system ") {
				continue
			}
			ap.appendTranscript(ap.formatUserBlock(m.Content))
		case llm.RoleAssistant:
			if m.Reasoning != "" {
				w, _ := ap.sv.Screen.Size()
				ap.appendTranscript(ap.formatReasoningBlock(m.Reasoning, 0, ap.expanded, w, false))
			}
			if m.Content != "" {
				w, _ := ap.sv.Screen.Size()
				ap.appendTranscript(fmt.Sprintf("%s\n\n", ap.ui.MarkdownWidthThemed(m.Content, w, ap.theme)))
			}
			for _, tc := range m.ToolCalls {
				if tc.Name == "finish_response" && m.Content == "" {
					var p struct {
						Text string `json:"text"`
					}
					if err := json.Unmarshal(tc.Arguments, &p); err == nil && p.Text != "" {
						w, _ := ap.sv.Screen.Size()
						ap.appendTranscript(fmt.Sprintf("%s\n\n", ap.ui.MarkdownWidthThemed(p.Text, w, ap.theme)))
					}
					continue
				}
				if ap.opts.Verbose {
					ap.appendTranscript(ap.ui.ToolCall(tc.Name, tc.Arguments, true))
				}
				w, _ := ap.sv.Screen.Size()
				ap.appendTranscript(components.FormatToolResultView(tc.Name, tc.Arguments, toolResults[tc.ID], ap.opts.Verbose, ap.expanded, ap.theme, w))
			}
		}
	}
}

func (ap *app) applySettings() {
	if v, ok := ap.settingsVals["tools.verbose"].(bool); ok {
		ap.opts.Verbose = v
	}
	if name, ok := ap.settingsVals["appearance.theme"].(string); ok && name != "" {
		ap.theme = components.ThemeByName(name)
		components.SetOverlayTheme(ap.theme)
	}
	// Submenus (pickers/settings/fields) follow the active theme too.
	components.SetOverlayTheme(ap.theme)
	if mt, ok := ap.settingsVals["agent.max_turns"].(string); ok {
		if n, err := strconv.Atoi(mt); err == nil {
			ap.opts.Agent.SetMaxTurns(n)
		}
	}
	if md, ok := ap.settingsVals["tools.max_diff_lines"].(string); ok {
		if n, err := strconv.Atoi(md); err == nil {
			components.SetMaxDiffLines(n)
		}
	}
}

// reasoningShown reports appearance.show_reasoning (default true).
func (ap *app) reasoningShown() bool {
	if v, ok := ap.settingsVals["appearance.show_reasoning"].(bool); ok {
		return v
	}
	return true
}

// liveTTYLiness returns appearance.live_tty_lines (default 5, min 1).
func (ap *app) liveTTYLiness() int {
	if s, ok := ap.settingsVals["appearance.live_tty_lines"].(string); ok {
		if n, err := strconv.Atoi(s); err == nil && n >= 1 {
			return n
		}
	}
	return 5
}

func (ap *app) markdownEnabled() bool {
	if v, ok := ap.settingsVals["markdown.enabled"].(bool); ok {
		return v
	}
	return true
}

func (ap *app) spinnerEnabled() bool {
	if v, ok := ap.settingsVals["spinner.enabled"].(bool); ok {
		return v
	}
	return true
}

func plural(n int, singular, pluralForm string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, singular)
	}
	return fmt.Sprintf("%d %s", n, pluralForm)
}

func wrapPlainLines(text string, width int) []string {
	if width < 10 {
		width = 10
	}
	var out []string
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		words := strings.Fields(raw)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		line := words[0]
		for _, w := range words[1:] {
			if len([]rune(line))+1+len([]rune(w)) > width {
				out = append(out, line)
				line = w
			} else {
				line += " " + w
			}
		}
		out = append(out, line)
	}
	return out
}

func estimateTokens(text string) int {
	n := len([]rune(text))
	if n == 0 {
		return 0
	}
	t := (n + 3) / 4
	if t < 1 {
		t = 1
	}
	return t
}

func stripNonSGR(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\033' && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && !((s[j] >= 'A' && s[j] <= 'Z') || (s[j] >= 'a' && s[j] <= 'z')) {
				j++
			}
			if j < len(s) {
				if s[j] == 'm' {
					sb.WriteString(s[i : j+1])
				}
				i = j
				continue
			}
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func (ap *app) resolveBackgroundMarkers(transcript string, width int) string {
	if !strings.Contains(transcript, "\x00BG:") {
		return transcript
	}
	innerW := width - 6
	if innerW < 24 {
		innerW = 24
	}
	tasksByID := map[string]target.TaskInfo{}
	for _, tgt := range ap.opts.Agent.Registry().Targets() {
		lt, ok := tgt.(*target.LocalTarget)
		if !ok || lt.Tasks() == nil {
			continue
		}
		for _, info := range lt.Tasks().List() {
			tasksByID[info.TaskID] = info
		}
	}
	lines := strings.Split(transcript, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(line, "\x00BG:") && strings.HasSuffix(line, "\x00") {
			id := line[len("\x00BG:") : len(line)-1]
			info, ok := tasksByID[id]
			if !ok {
				continue
			}
			block := ap.formatSingleBackgroundTask(info, innerW)
			if block != "" {
				out = append(out, strings.TrimSuffix(block, "\n"))
			}
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func (ap *app) formatSingleBackgroundTask(info target.TaskInfo, innerW int) string {
	secs := info.ElapsedMs / 1000
	var lines []string
	for _, rl := range strings.Split(strings.ReplaceAll(info.OutputTail, "\r\n", "\n"), "\n") {
		if idx := strings.LastIndexByte(rl, '\r'); idx >= 0 {
			rl = rl[idx+1:]
		}
		rl = stripNonSGR(rl)
		rl = strings.ReplaceAll(rl, "\t", "    ")
		if strings.TrimSpace(rl) == "" {
			continue
		}
		lines = append(lines, rl)
	}
	if !ap.expanded {
		latest := ""
		if len(lines) > 0 {
			latest = " " + components.ClampANSI(lines[len(lines)-1], innerW-12)
		}
		return fmt.Sprintf("  %s·%s %s%s%s %s(%ds, %s)%s%s\n", ap.theme.Dim, reset, ap.theme.Accent, info.TaskID, reset, ap.theme.Dim, secs, info.Status, reset, latest)
	}
	omitted := 0
	liveLines := ap.liveTTYLiness()
	if len(lines) > liveLines {
		omitted = len(lines) - liveLines
		lines = lines[len(lines)-liveLines:]
	}
	var sb strings.Builder
	hdr := components.ClampANSI(fmt.Sprintf("%s (%ds, %s) %s", info.TaskID, secs, info.Status, strings.Join(strings.Fields(info.Command), " ")), innerW)
	fmt.Fprintf(&sb, "  %s┌─%s %s%s%s\n", ap.theme.Border, reset, ap.theme.Dim, hdr, reset)
	if omitted > 0 {
		fmt.Fprintf(&sb, "  %s│%s %s… (%d earlier lines)%s\n", ap.theme.Border, reset, ap.theme.Dim, omitted, reset)
	}
	for _, line := range lines {
		clamped := components.ClampANSI(line, innerW)
		if strings.Contains(clamped, "\033[") {
			fmt.Fprintf(&sb, "  %s│%s %s%s\n", ap.theme.Border, reset, clamped, reset)
		} else {
			fmt.Fprintf(&sb, "  %s│%s %s\n", ap.theme.Border, reset, clamped)
		}
	}
	fmt.Fprintf(&sb, "  %s└%s\n", ap.theme.Border, strings.Repeat("─", innerW+1)+reset)
	return sb.String()
}

func (ap *app) formatLiveTTY(raw string, width int) string {
	innerW := width - 6
	if innerW < 24 {
		innerW = 24
	}
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	rawLines := strings.Split(norm, "\n")
	var lines []string
	for _, rl := range rawLines {
		// Handle bare \r progress-bar overwrites by keeping the last segment.
		if idx := strings.LastIndexByte(rl, '\r'); idx >= 0 {
			rl = rl[idx+1:]
		}
		rl = stripNonSGR(rl)
		rl = strings.ReplaceAll(rl, "\t", "    ")
		if strings.TrimSpace(rl) == "" {
			continue
		}
		lines = append(lines, rl)
	}
	omitted := 0
	liveLines := ap.liveTTYLiness()
	if len(lines) > liveLines {
		omitted = len(lines) - liveLines
		lines = lines[len(lines)-liveLines:]
	}
	var sb strings.Builder
	header := "live output"
	if ap.cmdLiveCmd != "" {
		header = components.ClampANSI(ap.cmdLiveCmd, innerW)
	}
	fmt.Fprintf(&sb, "  %s┌─%s %s%s%s\n", ap.theme.Border, reset, ap.theme.Dim, header, reset)
	if omitted > 0 {
		fmt.Fprintf(&sb, "  %s│%s %s… (%d earlier lines)%s\n", ap.theme.Border, reset, ap.theme.Dim, omitted, reset)
	}
	for _, line := range lines {
		clamped := components.ClampANSI(line, innerW)
		if strings.Contains(clamped, "\033[") {
			fmt.Fprintf(&sb, "  %s│%s %s%s\n", ap.theme.Border, reset, clamped, reset)
		} else {
			fmt.Fprintf(&sb, "  %s│%s %s\n", ap.theme.Border, reset, clamped)
		}
	}
	fmt.Fprintf(&sb, "  %s└%s\n", ap.theme.Border, strings.Repeat("─", innerW+1)+reset)
	return sb.String()
}

// contextUsage returns cached (used, limit, ratio) for the status line:
// used counts the ACTIVE transcript (compacted view when compacted, the
// main transcript otherwise) via Agent.ContextUsage. Recomputed only when
// the message count, compaction state, session, or model changes.
func (ap *app) contextUsage() (int, int, float64) {
	a := ap.opts.Agent
	sess := a.GetOrCreateSession(ap.sessionID)
	var compKey int64
	if sess.Compaction != nil {
		compKey = sess.Compaction.CreatedAt.UnixNano()
	}
	key := fmt.Sprintf("%s|%s|%d|%d", ap.sessionID, a.Model(), len(sess.Messages), compKey)
	if key != ap.usageKey {
		ap.usageKey = key
		ap.usageUsed, ap.usageLimit, ap.usageRatio = a.ContextUsage(sess)
	}
	return ap.usageUsed, ap.usageLimit, ap.usageRatio
}

// formatTokenCount renders a token count compactly: 950, 54.3k, 1.2M.
func formatTokenCount(n int) string {
	switch {
	case n >= 1_000_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e6), ".0") + "M"
	case n >= 1000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e3), ".0") + "k"
	default:
		return strconv.Itoa(n)
	}
}

func formatPercent(ratio float64) string {
	pct := ratio * 100
	if pct < 10 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", pct), ".0") + "%"
	}
	return fmt.Sprintf("%.0f%%", pct)
}

// statusLine builds the under-chatbox status row: context usage
// right-aligned. (The model name is shown in the banner only.)
func statusLine(theme components.Theme, w, used, limit int, ratio float64) string {
	right := fmt.Sprintf("%s · %s/%s tokens", formatPercent(ratio), formatTokenCount(used), formatTokenCount(limit))
	pad := w - len([]rune(right))
	if pad < 0 {
		pad = 0
	}
	return strings.Repeat(" ", pad) + theme.Accent + right + reset
}

// compactionBlockString renders a compaction summary as a full-width,
// screen-centered block: gradient rules spanning the terminal width with
// a centered "compaction" title, the summary as markdown (final) or raw
// streamed text (live), and a closing rule. Width is in terminal cells.
func (ap *app) compactionBlockString(summary string, w int, final bool) string {
	if w < 20 {
		w = 20
	}
	title := " compaction "
	avail := w - len([]rune(title))
	if avail < 0 {
		avail = 0
	}
	left := avail / 2
	right := avail - left
	header := ap.theme.Gradient(strings.Repeat("─", left)) +
		ap.theme.Bold + ap.theme.Accent + title + reset +
		ap.theme.Gradient(strings.Repeat("─", right))
	footer := ap.theme.Gradient(strings.Repeat("─", w))

	body := strings.TrimSpace(summary)
	if body == "" {
		body = "…"
	}
	var rendered string
	if final && ap.markdownEnabled() {
		rendered = strings.TrimRight(ap.ui.MarkdownWidth(body, w), "\n")
	} else {
		rendered = body
	}
	return header + "\n" + rendered + "\n" + footer
}

func (ap *app) formatReasoningBlock(text string, secs int, expanded bool, width int, live bool) string {
	tokens := estimateTokens(text)
	label := "Thought"
	if live {
		label = "Thinking"
	}
	var meta string
	if secs > 0 {
		meta = fmt.Sprintf("%ds · %d tokens", secs, tokens)
	} else {
		meta = fmt.Sprintf("%d tokens", tokens)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "  %s·%s %s %s%s%s\n", ap.theme.Dim, reset, ap.theme.Gradient(label), ap.theme.Dim, meta, reset)
	if !expanded {
		return sb.String()
	}
	innerW := width - 6
	if innerW < 16 {
		innerW = 16
	}
	lines := wrapPlainLines(strings.TrimSpace(text), innerW)
	for _, line := range lines {
		fmt.Fprintf(&sb, "   %s│%s %s%s%s\n", ap.theme.Border, reset, ap.theme.Dim, line, reset)
	}
	sb.WriteByte('\n')
	return sb.String()
}

func (ap *app) formatUserBlock(text string) string {
	const maxUserLines = 6
	lines := strings.Split(text, "\n")
	var sb strings.Builder
	sb.WriteByte('\n')
	if !ap.expanded && len(lines) > maxUserLines {
		chipBg := "\033[48;2;46;46;56m"
		sb.WriteString(ap.theme.Bold)
		sb.WriteString("> ")
		sb.WriteString(reset)
		sb.WriteString(ap.theme.Accent)
		sb.WriteString(lines[0])
		sb.WriteString(reset)
		fmt.Fprintf(&sb, "\n  %s%s[~Pasted %d lines]%s\n\n", chipBg, ap.theme.Accent, len(lines), reset)
		return sb.String()
	}
	for i, line := range lines {
		if i == 0 {
			sb.WriteString(ap.theme.Bold)
			sb.WriteString("> ")
			sb.WriteString(reset)
		} else {
			sb.WriteString("  ")
		}
		sb.WriteString(ap.theme.UserTextANSI())
		sb.WriteString(line)
		sb.WriteString(reset)
		sb.WriteByte('\n')
	}
	sb.WriteByte('\n')
	return sb.String()
}

func filterCommands(prefix string) []slashCommand {
	if !strings.HasPrefix(prefix, "/") {
		return nil
	}
	var out []slashCommand
	for _, c := range commands {
		if strings.HasPrefix(c.name, prefix) {
			out = append(out, c)
		}
	}
	return out
}
