package tui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"saki/internal/agent"
	"saki/internal/config"
	"saki/internal/llm"
	"saki/internal/skills"
	"saki/internal/target"
	"saki/internal/tui/components"

	"github.com/gdamore/tcell/v2"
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
	{name: "/models", desc: "switch provider & model"},
	{name: "/provider", desc: "switch LLM provider"},
	{name: "/reasoning", desc: "configure reasoning controls"},
	{name: "/vision", desc: "toggle multimodal image support"},
	{name: "/sessions", desc: "list and resume sessions"},
	{name: "/compact", desc: "compact context (auto at 93% full)"},
	{name: "/settings", desc: "configure module settings"},
	{name: "/targets", desc: "list attached targets"},
	{name: "/tasks", desc: "show planned tasks and step progress"},
	{name: "/skills", desc: "list loaded skills"},
	{name: "/tools", desc: "list available tools"},
	{name: "/terminal", desc: "toggle split-screen terminal pane"},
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
	asyncSessionGet
	asyncTasksGet
	asyncReasoningGet
	asyncCapabilitiesGet
	asyncConfigSave // postReasoning/postCapabilities confirmation (saveMsg/err)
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
	// createErr is a createProviderViaServer failure from the
	// add-provider fetch flow (surfaced, never ignored).
	createErr error
	// thenPickModel keeps /provider's two-step flow (switch, then
	// pick a model); the unified /models picker chooses in one step.
	thenPickModel bool
	// registry is the daemon's unified model registry (startup fetch).
	registry *remoteModelRegistry
	// remote-mode payloads (session fetch / task polling / config editors)
	session      *agent.Session
	usage        *remoteUsage
	tasks        []target.TaskInfo
	reasoning    *config.ReasoningConfig
	capabilities *config.CapabilitiesConfig
	saveMsg      string // transcript line for asyncConfigSave results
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

	// Structured transcript parts (see parts.go). partsGen bumps on
	// any append/toggle/reset; partsHash is a rolling FNV over
	// appended content for O(1) draw fingerprints.
	parts           []*part
	partByID        map[string]*part
	partsGen        uint64
	partsHash       uint64
	partsApproxLen  int
	assembleKey     string
	assembleVal     string
	assembleSpans   []collapsibleSpan
	themeGen        uint64
	streamBuf       strings.Builder
	streaming       bool
	reasoningBuf    strings.Builder
	reasoningActive bool
	reasoningStart  time.Time
	liveReasoning   *part // in-flight reasoning part (nil when not thinking)
	runErrShown     bool // an error event already surfaced this run
	userCancelled   bool // true only when user pressed Esc x2 or Ctrl+C
	// Live compaction streaming (compaction_delta events -> draw block).
	compactionBuf    strings.Builder
	compactionActive bool
	// Cached context-usage estimate for the status line (recomputed only
	// when the session grows / compacts / switches model).
	usageKey      string
	usageUsed     int
	usageLimit    int
	dispUsed      float64
	lastStreamDraw time.Time
	streamDirty    bool
	usageRatio    float64
	liveTurnChars int
	liveTurnMsgs  int
	liveTurnImgs  int
	// Draw-skip + stream-render caches (mobile responsiveness): a
	// draw whose fingerprint matches the previous frame is skipped,
	// and the glamour render of the streaming buffer is reused while
	// the buffer is unchanged (80ms spinner ticks otherwise
	// re-render the whole partial reply every tick).
	lastDrawKey     string
	streamRenderKey string
	streamRenderVal string
	streamRenderAt  time.Time
	streamPrefixKey string
	streamPrefixRaw string
	streamPrefixVal string
	lastModelText   string
	turnThoughts        int
	turnToolItems       []toolGroupItem
	workingItemExpanded map[int]bool
	phaseSpinBase       int
	activePlan          *agent.PlanState
	activePopupTaskID   string
	lastWakePoll        time.Time
	wakePolling         bool
	remoteWakeCh        chan string
	// Async backend operations (model fetching): running off-loop,
	// Esc-cancellable via fetchCancel, generation-guarded.
	asyncCh     chan asyncResult
	fetching    bool
	fetchGen    int
	fetchCancel context.CancelFunc
	// remote is non-nil in daemon-client mode (--server /
	// SAKI_SERVER_URL): the TUI only renders; the daemon applies.
	remote *remoteAPI
	// Remote-mode caches, written only on the UI loop (async results
	// land there): the last fetched session+usage (recompose() /
	// contextUsage() replay from these instead of the local agent),
	// the daemon's active model, and polled background tasks
	// (background-task parts). remoteSession is invalidated when
	// a run finishes (the daemon session moved on); sessionFetchGen
	// drops fetches that started before such an invalidation.
	remoteSession     *agent.Session
	remoteUsage       *remoteUsage
	remoteActiveModel string
	// modelRegistry caches the daemon's unified per-model registry
	// (fetched at startup) for capability badges in /models.
	modelRegistry       map[string]remoteModelRegistryEntry
	sessionFetchGen     int
	sessionFetching     bool
	sessionFetchingGen  int // gen of the in-flight fetch (cleared when it lands)
	pendingRecompose    bool
	remoteTasks         []target.TaskInfo
	remoteTasksAt       time.Time
	remoteTasksFetching bool
	cmdLiveBuf          strings.Builder
	cmdLiveCmd          string
	cmdLiveActive       bool
	cmdRunning          bool
	running             bool
	runCancel           context.CancelFunc
	toolCount           int
	lastArgs            []byte
	pendingArgs         map[string][]byte
	lastW               int
	lastH               int
	statusMsg           string
	activeGoal          string
	toolStart           time.Time // when the current tool started executing (for elapsed display); zero = none
	spinFrame           int
	spinTick            int

	buf       []rune
	draft     []rune
	cursor    int
	history   []string
	histIdx   int
	cmdSel    int
	ctrlCHint bool
	ctrlCAt   time.Time
	escHint   bool
	escAt     time.Time
	expanded  bool
	// Collapsible parts (see parts.go): per-content expand
	// overrides, draw generation, assembled spans of the last
	// frame, and in-flight tap candidates.
	blockOverrides map[string]bool
	blockSeq       int
	blocksGen      int
	blockSpans     []collapsibleSpan
	tapX, tapY     int
	tapAt          time.Time
	tapMarker      string
	pasting        bool
	pasteStart     int
	pasteEnd       int
	activeQuick    components.QuickMenu
	activePopup    *components.PopupBubble
	termPane       *components.TermPane
	termList       []*termItem
	nextTermID     int
	termOpen       bool
	termFocus      bool
	promptRegion   touchRegion
	termRegion     touchRegion
	pendingImages  []llm.ImagePart

	// outsideAsks carries human-in-the-loop outside-write approval
	// requests from the agent goroutine to the UI loop, which shows the
	// OutsideWriteQuickMenu and answers on resp.
	outsideAsks chan outsideAskRequest
}

type outsideAskRequest struct {
	path    string
	hilID   string
	preview string
	resp    chan<- target.OutsideWriteDecision
}

// Run starts the tcell v2 terminal UI with alternate screen buffer, mouse scrollback, and natural inline flow.
func Run(ctx context.Context, opts Options) error {
	sv, err := components.NewScreenView()
	if err != nil {
		return err
	}
	var exitApp *app
	defer func() {
		if exitApp == nil {
			return
		}
		w := exitApp.lastW
		if w <= 0 {
			w = 80
		}
		sessName := ""
		if exitApp.remoteSession != nil && exitApp.remoteSession.ID == exitApp.sessionID {
			sessName = exitApp.remoteSession.Name
		} else if exitApp.opts.Agent != nil {
			if s := exitApp.opts.Agent.GetOrCreateSession(exitApp.sessionID); s != nil {
				sessName = s.Name
			}
		}
		if sessName == "" {
			sessName = "(untitled)"
		}
		info := []string{
			"",
			fmt.Sprintf("%sSession:%s %s", exitApp.theme.Bold, reset, sessName),
			fmt.Sprintf("%sModel:%s   %s%s%s", exitApp.theme.Dim, reset, exitApp.theme.Dim, exitApp.activeModelName(), reset),
			fmt.Sprintf("%sID:%s      %s%s%s", exitApp.theme.Dim, reset, exitApp.theme.Dim, exitApp.sessionID, reset),
			fmt.Sprintf("%sResume:%s  %ssaki --continue %s%s", exitApp.theme.Dim, reset, exitApp.theme.Dim, exitApp.sessionID, reset),
		}
		fmt.Print("\n" + components.RenderBanner(exitApp.theme, w, info) + "\n")
	}()
	defer sv.Close()

	ui := components.NewManager()
	settingsVals := components.LoadSettings()
	if v, ok := settingsVals["tools.verbosity"].(string); ok && v != "" {
		opts.Verbose = strings.EqualFold(v, "Verbose")
	} else if v, ok := settingsVals["tools.verbose"].(bool); ok {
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
	activeProvName, activeModel := startupProviderModel(opts.Models, config.LoadState(), opts.Agent.ProviderName(), opts.Agent.Model())
	if activeModel != "" && opts.Agent.Model() == "" {
		// Saved provider/model was missing or empty: heal the empty
		// model ID with the first configured model (direct mode; the
		// remote cache below is healed from daemon state likewise).
		opts.Agent.SetModel(activeModel)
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
	exitApp = ap
	// Human-in-the-loop: outside-workspace writes block on the
	// OutsideWriteQuickMenu shown by the UI loop (see requestOutsideApproval).
	for _, t := range opts.Agent.Registry().Targets() {
		if lt, ok := t.(*target.LocalTarget); ok {
			lt.SetOutsideWriteApprover(ap.requestOutsideApproval)
			lt.SetOutsideWriteSource("tui-quickmenu")
		}
	}
	defer func() {
		for _, it := range ap.termList {
			if it.pane != nil {
				it.pane.Close()
			}
		}
		if ap.termPane != nil {
			ap.termPane.Close()
		}
	}()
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
	wakeCh := make(chan struct{}, 4)
	if ap.remote == nil && ap.opts.Agent != nil {
		ap.opts.Agent.Notifications().SetOnWake(func() {
			select {
			case wakeCh <- struct{}{}:
			default:
			}
		})
	}
	ticker := time.NewTicker(80 * time.Millisecond)
	defer ticker.Stop()

	ap.draw()

	for {
		select {
		case <-ctx.Done():
			return nil

		case <-ticker.C:
			redraw := false
			if !ap.running && ap.remote != nil && !ap.wakePolling && time.Since(ap.lastWakePoll) >= time.Second {
				ap.lastWakePoll = time.Now()
				ap.wakePolling = true
				if ap.remoteWakeCh == nil {
					ap.remoteWakeCh = make(chan string, 4)
				}
				sid := ap.sessionID
				ch := ap.remoteWakeCh
				go func() {
					pctx, cancel := context.WithTimeout(ap.ctx, 2*time.Second)
					prompt, _ := ap.remote.drainWake(pctx, sid)
					cancel()
					ch <- prompt
				}()
			}
			if ap.running || ap.fetching || ap.streamDirty {
				if ap.running || ap.fetching {
					ap.spinFrame++
					ap.spinTick++
				}
				ap.streamDirty = false
				redraw = true
			}
			if _, isPlan := ap.activeQuick.(*components.PlanQuickMenu); isPlan {
				ap.spinFrame++
				ap.spinTick++
				if ap.spinTick%12 == 0 {
					ap.refreshPlanQuickMenuData()
				}
				redraw = true
			}
			if ap.activePopup != nil && ap.activePopupTaskID != "" {
				ap.spinTick++
				if ap.spinTick%8 == 0 {
					ap.refreshTaskOutputPopup()
					redraw = true
				}
			}
			if sv.TickAutoScroll() {
				redraw = true
			}
			if redraw {
				ap.draw()
			}

		case msg := <-agentEvents:
			ap.handleAgentEvent(msg.ev)
			nonDelta := msg.ev.Type != "delta" && msg.ev.Type != "thinking" && msg.ev.Type != "cmd_output"
		drain:
			for i := 0; i < 64; i++ {
				select {
				case next := <-agentEvents:
					ap.handleAgentEvent(next.ev)
					if next.ev.Type != "delta" && next.ev.Type != "thinking" && next.ev.Type != "cmd_output" {
						nonDelta = true
					}
				default:
					break drain
				}
			}
			if nonDelta || time.Since(ap.lastStreamDraw) >= 40*time.Millisecond {
				ap.lastStreamDraw = time.Now()
				ap.streamDirty = false
				ap.draw()
			} else {
				ap.streamDirty = true
			}

		case note := <-ap.remoteWakeCh:
			ap.wakePolling = false
			if note != "" && !ap.running && ap.remote != nil {
				if line := ap.formatWakeNotification(note); line != "" {
					ap.appendTranscript(line)
				}
				ap.running = true
				ap.runErrShown = false
				ap.userCancelled = false
				ap.toolCount = 0
				ap.statusMsg = ""
				ap.toolStart = time.Time{}
				runCtx, runCancel := context.WithCancel(ap.ctx)
				ap.runCancel = runCancel
				go func(prompt string) {
					defer runCancel()
					_, err := ap.remote.chatStream(runCtx, ap.sessionID, prompt, nil, func(ev agent.Event) {
						agentEvents <- agentEvMsg{ev: ev}
					})
					agentDone <- err
				}(note)
				ap.draw()
			}

		case <-wakeCh:
			if !ap.running && ap.remote == nil && ap.opts.Agent != nil {
				if note := ap.opts.Agent.Notifications().DrainPrompt(); note != "" {
					if line := ap.formatWakeNotification(note); line != "" {
						ap.appendTranscript(line)
					}
					ap.running = true
					ap.runErrShown = false
					ap.userCancelled = false
					ap.toolCount = 0
					ap.statusMsg = ""
					ap.toolStart = time.Time{}
					runCtx, runCancel := context.WithCancel(ap.ctx)
					ap.runCancel = runCancel
					go func(prompt string) {
						defer runCancel()
						_, err := ap.opts.Agent.RunWithImages(runCtx, ap.sessionID, prompt, nil, func(ev agent.Event) {
							agentEvents <- agentEvMsg{ev: ev}
						})
						agentDone <- err
					}(note)
					ap.draw()
				}
			}

		case res := <-ap.asyncCh:
			ap.handleAsyncResult(res)
			ap.draw()

		case req := <-ap.outsideAsks:
			ap.setOutsideWriteQuickMenu(req)
			ap.lastDrawKey = ""
			ap.draw()

		case runErr := <-agentDone:
			ap.finalizeLiveReasoning("")
			ap.noteRunError(runErr)
			if runErr != nil {
				// Keep the surfaced error visible instead of wiping it via replaySession.
				ap.pendingRecompose = false
			}
			ap.runErrShown = false
			ap.userCancelled = false
			ap.running = false
			ap.runCancel = nil
			if runErr == nil {
				ap.appendTurnFooter()
			}
			if ap.remote != nil {
				// Refresh the settled daemon session after every run so
				// token usage and replay stay current (keep existing
				// cached usage until the fetch lands so the counter
				// never drops to 0).
				ap.sessionFetchGen++
				ap.startSessionFetch()
			} else {
				ap.liveTurnChars = 0
				ap.liveTurnMsgs = 0
				ap.liveTurnImgs = 0
			}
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
			case *tcell.EventInterrupt:
				// Wakeup from background PTY output; draw() checks TermPane.Version().
				ap.draw()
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
				if ap.activePopup != nil {
					if act, done := ap.activePopup.HandleEvent(e); done {
						cb := ap.activePopup.OnAction
						ap.activePopup = nil
						ap.lastDrawKey = ""
						if cb != nil {
							cb(act)
						}
						ap.draw()
					}
					continue
				}
				btns := e.Buttons()
				mx, my := e.Position()
				if btns&tcell.WheelUp != 0 {
					sv.ClearSelection()
					sv.ScrollUp(3)
					ap.draw()
				} else if btns&tcell.WheelDown != 0 {
					sv.ClearSelection()
					sv.ScrollDown(3)
					ap.draw()
				} else if btns&tcell.Button1 != 0 {
					// Record a tap candidate for collapsible-block
					// toggling; the toggle fires on release (below)
					// so drag-selection starting on a block works.
					ap.tapX, ap.tapY, ap.tapAt = mx, my, time.Now()
					ap.tapMarker = ""
					if !(ap.termOpen && mx >= ap.termRegion.left) {
						ap.tapMarker = ap.markerAtRow(my)
					}
					if action := touchFocusAction(mx, my, ap.termOpen, ap.termRegion, ap.promptRegion); action != "" {
						nextFocus := action == "term"
						if nextFocus != ap.termFocus {
							ap.termFocus = nextFocus
							ap.tapMarker = ""
							sv.ClearSelection()
							ap.draw()
							continue
						}
					}
					if sv.HandleSelection(e) {
						ap.draw()
					}
				} else if btns == 0 {
					handled := sv.HandleSelection(e)
					// Tap (press+release on the same cell, brief)
					// on a thought/command block toggles just it.
					if ap.tapMarker != "" && time.Since(ap.tapAt) < 600*time.Millisecond && my == ap.tapY && mx >= ap.tapX-1 && mx <= ap.tapX+1 {
						ap.toggleBlock(ap.tapMarker)
						sv.ClearSelection()
						ap.draw()
						continue
					}
					ap.tapMarker = ""
					if handled {
						ap.draw()
					}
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
	ap.appendRaw(s)
}

// noteRunError surfaces a run's terminal error in the transcript
// when no error event already did (e.g. mid-stream SSE break or a
// direct-mode run failure with no event). User-initiated cancels
// (context.Canceled) stay silent. Called once per run from the
// agentDone case; runErrShown is reset at each run start and set
// by the "error" event handler.
func (ap *app) noteRunError(err error) {
	if err == nil || ap.runErrShown {
		return
	}
	if errors.Is(err, context.Canceled) && ap.userCancelled {
		return
	}
	ap.runErrShown = true
	ap.appendTranscript(fmt.Sprintf("\n%serror: %s%s\n\n", dim, err.Error(), reset))
}

func (ap *app) modelMarkdownWidth(w int) int {
	if ap.theme.IsBlocky("model") {
		return components.BlockInnerWidth(w)
	}
	return w
}

// appendModelText appends model output ensuring exactly one blank
// line separates it from whatever precedes it (tool calls/results,
// thought blocks, user text) and one blank line follows it.
func (ap *app) appendModelText(s string) {
	if s == "" {
		return
	}
	if ap.lastModelText == s {
		return
	}
	ap.lastModelText = s
	switch {
	case ap.partsEndBlankLine():
		// already exactly one blank line
	case ap.partsEndNewline():
		ap.appendTranscript("\n")
	case len(ap.parts) > 0:
		ap.appendTranscript("\n\n")
	}
	if ap.theme.IsBlocky("model") {
		w := ap.lastW
		if w <= 0 {
			w = 80
		}
		trimmed := strings.TrimRight(s, "\n")
		var lines []string
		for _, line := range strings.Split(trimmed, "\n") {
			if len(components.ParseANSILine(line, ap.theme.Base)) > components.BlockInnerWidth(w) && !strings.Contains(line, "\033[") {
				lines = append(lines, wrapPlainLines(line, components.BlockInnerWidth(w))...)
			} else {
				lines = append(lines, line)
			}
		}
		ap.appendTranscript(components.RenderBlockyBlock(ap.theme, w, ap.theme.Border, "model", lines))
		ap.appendTranscript("\n")
		return
	}
	ap.appendTranscript(s)
	if !strings.HasSuffix(s, "\n") {
		ap.appendTranscript("\n")
	}
	ap.appendTranscript("\n")
}

func (ap *app) handleAgentEvent(ev agent.Event) {
	switch ev.Type {
	case "compaction":
		ap.compactionActive = false
		ap.compactionBuf.Reset()
		ap.liveTurnChars = len([]rune(ev.Content))
		ap.liveTurnMsgs = 1
		ap.liveTurnImgs = 0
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
		ap.liveTurnChars += len([]rune(ev.Content))
		if ap.toolVerbosity() == "simplified" {
			ap.reasoningActive = true
			return
		}
		if !ap.reasoningShown() {
			return
		}
		if !ap.reasoningActive {
			ap.reasoningActive = true
			ap.reasoningStart = time.Now()
			ap.startLiveReasoning(ev.Content)
		} else {
			ap.appendLiveReasoningDelta(ev.Content)
		}
	case "reasoning":
		ap.turnThoughts++
		if ap.toolVerbosity() == "simplified" || !ap.reasoningShown() {
			ap.finalizeLiveReasoning(ev.Content)
			ap.reasoningActive = false
			ap.reasoningBuf.Reset()
			return
		}
		if ap.liveReasoning != nil {
			ap.finalizeLiveReasoning(ev.Content)
		} else if ap.reasoningActive {
			secs := int(time.Since(ap.reasoningStart).Seconds())
			if secs < 1 {
				secs = 1
			}
			ap.appendReasoningBlock(ev.Content, secs)
		} else {
			// Final reasoning arrived without deltas (non-streaming
			// provider): still show it as a block.
			ap.appendReasoningBlock(ev.Content, 1)
		}
		ap.reasoningActive = false
		ap.reasoningBuf.Reset()
	case "assistant_delta":
		ap.liveTurnChars += len([]rune(ev.Content))
		ap.streaming = true
		ap.streamBuf.WriteString(ev.Content)
	case "mode":
		if ev.Content == string(agent.ModeInspect) || ev.Content == string(agent.ModeDone) {
			ap.activeGoal = ""
		} else if ev.ToolResult != "" {
			ap.activeGoal = ev.ToolResult
		}
	case "plan":
		var ps agent.PlanState
		if json.Unmarshal([]byte(ev.Content), &ps) == nil {
			ap.activePlan = &ps
			ap.syncPlanQuickMenu()
			if ev.ToolName == "create" {
				ap.appendTranscript(ap.formatPlanCreated(&ps))
			} else if ev.ToolResult == "done" {
				ap.appendTranscript(ap.formatPlanStepDone(&ps, ev.ToolName))
			}
			if rs := ps.RunningStep(); rs != nil {
				ap.statusMsg = fmt.Sprintf("Step %d: %s", rs.ID, rs.Title)
			}
		}
	case "tool_batch":
		ap.toolCount = ev.BatchSize
		if ev.BatchSize > 1 {
			ap.statusMsg = fmt.Sprintf("Preparing toolcalls (%d)", ev.BatchSize)
		} else {
			ap.statusMsg = ""
		}
	case "tool_call":
		ap.liveTurnMsgs++
		ap.liveTurnChars += len([]rune(ev.ToolName))
		if ev.ToolCall != nil {
			ap.liveTurnChars += len([]rune(string(ev.ToolCall.Arguments)))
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
		ap.liveTurnMsgs++
		ap.liveTurnChars += len([]rune(ev.ToolResult))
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
		// Buffer consecutive tool results into a live collapsible summary
		// group (click/tap to expand); verbose mode shows each call inline;
		// simplified mode summarizes the whole turn at turn end.
		switch ap.toolVerbosity() {
		case "verbose":
			if !ap.appendToolBlock(ev.ToolName, args, ev.ToolResult) {
				w, _ := ap.sv.Screen.Size()
				ap.appendTranscript(components.FormatToolResultView(ev.ToolName, args, ev.ToolResult, true, ap.expanded, ap.theme, w))
			}
		case "simplified":
			if ev.ToolName != "set_session_name" && ev.ToolName != "finish_response" && ev.ToolName != "enter_edit_mode" {
				ap.turnToolItems = append(ap.turnToolItems, toolGroupItem{name: ev.ToolName, args: args, result: ev.ToolResult})
			}
		default:
			if !ap.appendToolGroupItem(ev.ToolName, args, ev.ToolResult) {
				if !ap.appendToolBlock(ev.ToolName, args, ev.ToolResult) {
					w, _ := ap.sv.Screen.Size()
					ap.appendTranscript(components.FormatToolResultView(ev.ToolName, args, ev.ToolResult, ap.opts.Verbose, ap.expanded, ap.theme, w))
				}
			}
		}
		if last := ap.lastPart(); last != nil && last.kind == partToolGroup {
			if s := formatToolGroupSummary(last.group); s != "" {
				ap.statusMsg = s
			}
		}
		if ev.ToolName == "run_command" && strings.Contains(ev.ToolResult, `"status": "backgrounded"`) {
			var bg struct {
				TaskID string `json:"task_id"`
			}
			if json.Unmarshal([]byte(ev.ToolResult), &bg) == nil && bg.TaskID != "" {
				ap.appendBackgroundPart(bg.TaskID)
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
		ap.streamRenderKey = ""
		ap.streamRenderVal = ""
		ap.streamPrefixKey = ""
		ap.streamPrefixRaw = ""
		ap.streamPrefixVal = ""
		if ap.toolVerbosity() == "simplified" && (ap.turnThoughts > 0 || len(ap.turnToolItems) > 0) {
			secs := (ap.spinTick - ap.phaseSpinBase) / 20
			if len(ap.turnToolItems) > 0 {
				for _, it := range ap.turnToolItems {
					ap.appendToolGroupItem(it.name, it.args, it.result)
				}
			} else if summary := formatSimplifiedTurnSummary(ap.turnThoughts, nil); summary != "" {
				ap.appendTranscript(fmt.Sprintf("\n  %sWorked for %ds >%s\n    %s└─ %s%s\n", ap.theme.Dim, secs, reset, ap.theme.Dim, summary, reset))
			}
			ap.turnThoughts = 0
			ap.turnToolItems = nil
			ap.workingItemExpanded = nil
			ap.phaseSpinBase = ap.spinTick
		}
		if ap.markdownEnabled() {
			w, _ := ap.sv.Screen.Size()
			ap.appendModelText(ap.ui.MarkdownWidthThemed(ev.Content, ap.modelMarkdownWidth(w), ap.theme))
		} else {
			ap.appendModelText(ev.Content)
		}
	case "task_done":
		ap.appendTranscript(fmt.Sprintf("  %s·%s Task %s%s%s %s\n", ap.theme.Dim, reset, ap.theme.Accent, ev.ToolName, reset, ev.ToolResult))
	case "hil_request":
		ap.setOutsideWriteQuickMenu(outsideAskRequest{path: ev.Content, hilID: ev.ToolName, preview: ev.ToolResult})
		ap.lastDrawKey = ""
	case "retry":
		ap.appendTranscript(fmt.Sprintf("%s%s: %s%s\n", dim, ev.Content, ev.Error, reset))
		ap.statusMsg = ev.Content
		ap.toolStart = time.Time{}
	case "error":
		ap.runErrShown = true
		ap.finalizeLiveReasoning("")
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
func (ap *app) drawFingerprint(w, h int) string {
	fh := fnv.New64a()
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
	var termVer uint64
	if ap.termPane != nil {
		termVer = ap.termPane.Version()
	}
	quickKey := ""
	if ap.activePopup != nil {
		quickKey = fmt.Sprintf("popup:%s:%d:%s", ap.activePopup.Title, ap.activePopup.Index, strings.Join(ap.activePopup.Body, "\n"))
	} else if ap.activeQuick != nil {
		quickKey = ap.activeQuick.Name()
		if ow, ok := ap.activeQuick.(*components.OutsideWriteQuickMenu); ok {
			quickKey = fmt.Sprintf("%s:%d:%s", quickKey, ow.Index, ow.Path)
		}
	}
	return fmt.Sprintf("%#v|%d|%d|%x|%s|%s|%d|%d|%d|%d|%d|%t|%t|%t|%t|%d|%s|%s|%d|%s|%d|%d|%t|%s|%t|%t|%#v|%t|%t|%d|%d|%x|%d|%d|%s",
		ap.theme, w, h, fh.Sum64(), string(ap.buf), ap.sessionID,
		ap.cursor, ap.histIdx, ap.cmdSel, ap.spinFrame, ap.spinTick,
		ap.running, ap.ctrlCHint, ap.escHint, ap.expanded,
		ap.sv.ScrollOffset, ap.sv.SelectionKey(), ap.statusMsg,
		ap.toolCount, ap.activeGoal, ap.usageUsed, ap.liveTurnTokens(), ap.pasting, ap.cmdLiveCmd, ap.fetching,
		ap.remoteTasksFetching, ap.remoteTasks,
		ap.termOpen, ap.termFocus, termVer, ap.blocksGen,
		ap.partsHash, ap.partsGen, ap.themeGen, quickKey)
}

// termSideWidth returns the width of the side-by-side terminal pane
// for a screen of w columns (0 if there is not enough room).
func termSideWidth(w, h int) int {
	cols := components.TermPaneWidth(components.ComputeScreenLayout(w, h))
	if cols > w-10 {
		cols = w - 10
	}
	if cols < 10 {
		return 0
	}
	return cols
}

func (ap *app) draw() {
	w, h := ap.sv.Screen.Size()
	if w < 1 {
		w = 80
	}
	// Side-by-side terminal pane: when open it owns the right-hand
	// columns and the chat UI (transcript, prompt, status line) wraps
	// into the remaining left columns.
	termCols := 0
	if ap.termOpen && ap.termPane != nil {
		termCols = termSideWidth(w, h)
	}
	cw := w - termCols
	if cw < 1 {
		cw = 1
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
	drawKey := ap.drawFingerprint(w, h)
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
	header := components.RenderBanner(ap.theme, cw, info)

	// Assemble structured parts (cached renders; cheap when only
	// live buffers changed) and offset tap spans by the header.
	partsText, spans := ap.assembleParts(cw)
	headerLines := strings.Count(header, "\n")
	ap.blockSpans = make([]collapsibleSpan, len(spans))
	for i, sp := range spans {
		ap.blockSpans[i] = collapsibleSpan{id: sp.id, start: sp.start + headerLines, end: sp.end + headerLines}
	}

	transcript := header + partsText
	if ap.compactionActive && ap.compactionBuf.Len() > 0 {
		// Live-streamed compaction summary (final block lands in the
		// transcript on the "compaction" event, markdown-rendered).
		transcript += "\n" + ap.compactionBlockString(ap.compactionBuf.String(), cw, false) + "\n"
	}
	if ap.cmdLiveActive && ap.cmdLiveBuf.Len() > 0 {
		transcript += ap.formatLiveTTY(ap.cmdLiveBuf.String(), cw)
	}
	if ap.running && ap.toolVerbosity() == "simplified" {
		startLine := strings.Count(transcript, "\n")
		secs := (ap.spinTick - ap.phaseSpinBase) / 20
		if secs < 0 {
			secs = 0
		}
		arrow := ">"
		if ap.expanded {
			arrow = "v"
		}
		label := shimmerText(ap.theme, fmt.Sprintf("Working %ds %s", secs, arrow), ap.spinFrame)
		if ap.spinnerEnabled() {
			transcript += fmt.Sprintf("\n  %s %s\n", ap.theme.Gradient(brailleFrames[ap.spinFrame%len(brailleFrames)]), label)
		} else {
			transcript += fmt.Sprintf("\n  %s\n", label)
		}
		hdrEndLine := strings.Count(transcript, "\n")
		if ap.expanded {
			ap.blockSpans = append(ap.blockSpans, collapsibleSpan{id: "working_live", start: startLine, end: hdrEndLine})
			for i, it := range ap.turnToolItems {
				itStart := strings.Count(transcript, "\n")
				itExp := ap.workingItemExpanded != nil && ap.workingItemExpanded[i]
				transcript += components.FormatToolResultView(it.name, it.args, it.result, false, itExp, ap.theme, cw)
				itEnd := strings.Count(transcript, "\n")
				if itEnd > itStart {
					ap.blockSpans = append(ap.blockSpans, collapsibleSpan{id: fmt.Sprintf("working_item_%d", i), start: itStart, end: itEnd})
				}
			}
		} else {
			summary := formatSimplifiedTurnSummary(ap.turnThoughts, ap.turnToolItems)
			if ap.reasoningActive {
				if summary != "" {
					summary = "Still thinking · " + summary
				} else {
					summary = "Still thinking"
				}
			}
			if summary != "" {
				transcript += fmt.Sprintf("    %s└─ %s%s\n", ap.theme.Dim, summary, reset)
			}
			endLine := strings.Count(transcript, "\n")
			ap.blockSpans = append(ap.blockSpans, collapsibleSpan{id: "working_live", start: startLine, end: endLine})
		}
	}

	if ap.streaming && ap.streamBuf.Len() > 0 {
		blockyModel := ap.theme.IsBlocky("model")
		if ap.markdownEnabled() {
			// Cache the glamour render of the streaming buffer:
			// spinner ticks re-enter draw() far more often than new
			// tokens arrive, and re-rendering the whole partial
			// reply each time is O(n^2) over a long stream.
			streamText := ap.streamBuf.String()
			cacheKey := fmt.Sprintf("%#v|%v|%d|%s", ap.theme, blockyModel, cw, streamText)
			if ap.streamRenderKey != cacheKey && (ap.streamRenderVal == "" || time.Since(ap.streamRenderAt) >= 60*time.Millisecond) {
				rendered := ap.renderStreamMarkdown(streamText, cw, blockyModel)
				ap.streamRenderVal = rendered
				ap.streamRenderKey = cacheKey
				ap.streamRenderAt = time.Now()
			}
			transcript += "\n" + ap.streamRenderVal
		} else if blockyModel {
			lines := wrapPlainLines(ap.streamBuf.String(), components.BlockInnerWidth(cw))
			transcript += "\n" + components.RenderBlockyBlock(ap.theme, cw, ap.theme.Border, "model", lines)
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
	if pm, ok := ap.activeQuick.(*components.PlanQuickMenu); ok {
		pm.SpinFrame = ap.spinFrame
	}
	if ap.running {
		if ap.toolVerbosity() != "simplified" {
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
			maxLabel := cw - 3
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
			for _, qline := range ap.activeQuick.Render(ap.theme, cw) {
				rows = append(rows, components.ParseANSILine(qline, ap.sv.BaseStyle))
			}
			promptRows = append(rows, promptRows...)
		}
		if ap.activeQuick != nil && ap.activeQuick.Position() == components.QuickMenuBelow {
			for _, qline := range ap.activeQuick.Render(ap.theme, cw) {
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
			for i := 0; i < len(allCells); i += cw {
				end := i + cw
				if end > len(allCells) {
					end = len(allCells)
				}
				innerRows = append(innerRows, allCells[i:end])
			}
			if len(innerRows) == 0 {
				innerRows = [][]components.StyledCell{nil}
			}
			totalLen := len(allCells)
			curRow = 1 + (totalLen / cw)
			curCol = totalLen % cw
			if curCol >= cw {
				curCol = cw - 1
			}
		} else if bufLines > maxPromptLines {
			chipBg := "\033[48;2;46;46;56m"
			chip := fmt.Sprintf("%s%s[~Pasted %d lines]%s", chipBg, ap.theme.Accent, bufLines, reset)
			line := fmt.Sprintf("%s>%s %s ", ap.theme.Bold, reset, chip)
			allCells := components.ParseANSILine(line, ap.sv.BaseStyle)
			innerRows = [][]components.StyledCell{allCells}
			curRow = 1
			curCol = len(allCells)
			if curCol >= cw {
				curCol = cw - 1
			}
		} else {
			// Wrap prompt character-by-character so cursor coordinates always match exactly.
			promptText := "> " + rawBuf
			var curLine []components.StyledCell
			baseRunes := []rune(promptText)
			inFileTag := pillRuneMask(baseRunes, defaultMentionPrefixes)
			for idx, r := range baseRunes {
				if r == '\n' {
					innerRows = append(innerRows, curLine)
					curLine = nil
					continue
				}
				st := ap.sv.BaseStyle
				if idx < 2 {
					st = st.Bold(true)
				} else if inFileTag[idx] {
					st = st.Bold(true).Reverse(true)
				}
				curLine = append(curLine, components.StyledCell{R: r, Style: st})
				if len(curLine) >= cw {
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
					if curCol >= cw {
						curRow++
						curCol = 0
					}
				}
			}
		}

		if ap.activeQuick != nil && ap.activeQuick.Position() == components.QuickMenuAbove {
			for _, qline := range ap.activeQuick.Render(ap.theme, cw) {
				promptRows = append(promptRows, components.ParseANSILine(qline, ap.sv.BaseStyle))
			}
		}

		// Frame the prompt between two thin gradient horizontal rules
		rule := components.ParseANSILine(ap.theme.Gradient(strings.Repeat("─", cw)), ap.sv.BaseStyle)
		promptRows = make([][]components.StyledCell, len(promptRows), len(promptRows)+len(innerRows)+2)
		promptRows = append(promptRows, rule)
		promptRows = append(promptRows, innerRows...)
		promptRows = append(promptRows, rule)

		if ap.activeQuick != nil && ap.activeQuick.Position() == components.QuickMenuBelow {
			for _, qline := range ap.activeQuick.Render(ap.theme, cw) {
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

	var sideRows []string
	if termCols > 0 && ap.termPane != nil {
		ap.termPane.Resize(termCols-1, h-2)
		sideRows = ap.termPane.Render(ap.theme, termCols, h, ap.termFocus)
	}

	// Status line under the chatbox: active-context usage, right-aligned.
	// Counts the compacted (active) transcript, or the main transcript
	// when never compacted.
	used, limit, ratio := ap.contextUsage()
	if limit > 0 {
		diff := float64(used) - ap.dispUsed
		if math.Abs(diff) < 1 || (ap.dispUsed == 0 && !ap.running) {
			ap.dispUsed = float64(used)
		} else {
			ap.dispUsed += diff * 0.25
		}
		used = int(math.Round(ap.dispUsed))
		ratio = ap.dispUsed / float64(limit)
		if ratio > 1 {
			ratio = 1
		}
	}
	addExtra(statusLineWithModel(ap.theme, cw, ap.activeModelName(), os.Getenv("TERM"), used, limit, ratio))

	ap.sv.DeferShow = ap.activePopup != nil
	ap.sv.RenderSplit(transcript, promptRows, extraRows, curRow, curCol, termCols, sideRows)
	ap.sv.DeferShow = false
	if ap.activePopup != nil {
		ap.activePopup.Draw(ap.sv.Screen, ap.theme)
		ap.sv.Screen.HideCursor()
		ap.sv.Screen.Show()
	}
	pY := ap.sv.LastPromptY()
	ap.promptRegion = touchRegion{left: 0, right: cw, top: pY, bot: pY + len(promptRows)}
	if termCols > 0 {
		ap.termRegion = touchRegion{left: cw, right: w, top: 0, bot: h}
	} else {
		ap.termRegion = touchRegion{}
	}
	if ap.running || ap.termFocus {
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
	if ap.activePopup != nil {
		if act, done := ap.activePopup.HandleEvent(e); done {
			cb := ap.activePopup.OnAction
			ap.activePopup = nil
			ap.lastDrawKey = ""
			if cb != nil {
				cb(act)
			}
		} else {
			ap.lastDrawKey = ""
		}
		return false
	}
	if ap.activeQuick != nil {
		if consumed, done := ap.activeQuick.HandleKey(e); consumed {
			ap.lastDrawKey = ""
			if done {
				ap.activeQuick = nil
			}
			return false
		}
	}
	if ap.termOpen && ap.termFocus && ap.termPane != nil {
		if e.Key() == tcell.KeyTab {
			ap.termFocus = false
			return false
		}
		if !ap.termPane.Running() {
			// Shell already exited; Tab/Esc closes focus cleanly.
			if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyEnter {
				ap.termOpen = false
				ap.termFocus = false
				ap.termPane.Close()
				ap.termPane = nil
			}
			return false
		}
		ap.termPane.HandleKey(e)
		return false
	}
	if isCtrlC(e) {
		ap.escHint = false
		if ap.ctrlCHint && time.Since(ap.ctrlCAt) < hintWindow {
			if ap.runCancel != nil {
				ap.userCancelled = true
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
			return false
		}
		if ap.termOpen && ap.termPane != nil {
			ap.termFocus = true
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
					ap.userCancelled = true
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
			if !ap.deleteFileTagAtCursor() {
				ap.buf = append(ap.buf[:ap.cursor-1], ap.buf[ap.cursor:]...)
				ap.cursor--
			}
			ap.cmdSel = 0
			ap.syncFileQuickMenu()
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
		ap.runErrShown = false
		ap.userCancelled = false
		ap.toolCount = 0
		ap.statusMsg = ""
		ap.toolStart = time.Time{}
		runCtx, runCancel := context.WithCancel(ap.ctx)
		ap.runCancel = runCancel
		imgs := ap.pendingImages
		ap.pendingImages = nil
		ap.liveTurnChars = len([]rune(val))
		ap.liveTurnMsgs = 1
		ap.liveTurnImgs = len(imgs)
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
		}(expandMentionNotifications(val), imgs)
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
		ap.syncFileQuickMenu()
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
	case "/skills":
		var list []skills.Skill
		if ap.remote != nil {
			ctx, cancel := context.WithTimeout(ap.ctx, 5*time.Second)
			got, err := ap.remote.listSkills(ctx)
			cancel()
			if err != nil {
				ap.appendTranscript(fmt.Sprintf("%serror fetching skills: %v%s\n\n", dim, err, reset))
				return false
			}
			list = got
		} else {
			list = skills.Load(ap.targetRoot()).Skills
		}
		if len(list) == 0 {
			ap.appendTranscript(fmt.Sprintf("%sno skills loaded%s\n\n", dim, reset))
			return false
		}
		for _, sk := range list {
			ap.appendTranscript(fmt.Sprintf("  %s%-18s%s %s%s%s\n", bold, sk.Name, reset, dim, sk.Description, reset))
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
		if ap.remote == nil {
			ap.recompose()
		}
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
	case "/tasks":
		ap.openPlanQuickMenu()
		return false
	case "/terminal":
		if len(ap.termList) == 0 {
			ap.spawnTerminal()
			return false
		}
		ap.openTerminalQuickMenu()
		return false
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
	// Fail loudly on an unexpanded {ENV_VAR} key instead of sending a
	// literal-placeholder (or empty) bearer token to the endpoint.
	if missing := config.UnsetEnvVars(apiKey); len(missing) > 0 {
		ap.appendTranscript(fmt.Sprintf("%serror fetching models: env var %s is not set%s\n\n", dim, missing[0], reset))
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
		var createErr error
		if serverURL != "" {
			if add != nil {
				cp := *add
				cp.base, cp.key = baseURL, apiKey
				// Never silently ignore a daemon-side provider
				// creation failure: carry it to finishAddProvider,
				// which surfaces the exact error, then continue to
				// the fetch/manual-entry flow as before.
				createErr = createProviderViaServer(ctx, serverURL, &cp)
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
		case ap.asyncCh <- asyncResult{kind: asyncFetchModels, gen: gen, provName: provName, baseURL: baseURL, fetched: fetched, err: err, add: add, createErr: createErr}:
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
		// Best-effort (last, so it cannot delay the rest): cache the
		// unified registry for /models badges.
		if reg, err := ap.remote.getModelRegistry(ctx); err == nil {
			res.registry = reg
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

// startSessionFetch fetches the current session from the daemon
// (off-loop) for recompose(); the replay happens in
// handleAsyncResult when pendingRecompose is set.
func (ap *app) startSessionFetch() {
	if ap.remote == nil || ap.sessionFetching {
		return
	}
	ap.sessionFetching = true
	ap.sessionFetchGen++
	gen := ap.sessionFetchGen
	ap.sessionFetchingGen = gen
	sid := ap.sessionID
	go func() {
		ctx, cancel := context.WithTimeout(ap.ctx, 30*time.Second)
		defer cancel()
		res, err := ap.remote.getSession(ctx, sid)
		out := asyncResult{kind: asyncSessionGet, gen: gen, err: err}
		if res != nil {
			out.session = res.Session
			usage := res.Usage
			out.usage = &usage
		}
		select {
		case ap.asyncCh <- out:
		case <-ap.ctx.Done():
		}
	}()
}

// ensureRemoteTasksFetch polls background tasks from the daemon at
// most once a second (and only while a draw actually needs them —
// see background-task parts). Results land via asyncTasksGet.
func (ap *app) ensureRemoteTasksFetch() {
	if ap.remote == nil || ap.remoteTasksFetching {
		return
	}
	if !ap.remoteTasksAt.IsZero() && time.Since(ap.remoteTasksAt) < time.Second {
		return
	}
	ap.remoteTasksFetching = true
	go func() {
		ctx, cancel := context.WithTimeout(ap.ctx, 10*time.Second)
		defer cancel()
		tasks, err := ap.remote.getTasks(ctx)
		select {
		case ap.asyncCh <- asyncResult{kind: asyncTasksGet, tasks: tasks, err: err}:
		case <-ap.ctx.Done():
		}
	}()
}

// activeModelName is the model the config editors should target:
// the daemon's active model in remote mode, the local agent's else.
func (ap *app) activeModelName() string {
	if ap.remote != nil && ap.remoteActiveModel != "" {
		return ap.remoteActiveModel
	}
	return ap.opts.Agent.Model()
}

// startupProviderModel resolves the provider/model to start with.
// The saved state (state.json) wins, then the agent's env-derived
// provider/model; if that still leaves an empty model ID (saved
// provider/model missing or empty), it falls back to the first
// configured model — the resolved provider's first entry, else the
// first entry of the first provider (sorted) that has any.
func startupProviderModel(models config.ModelsConfig, saved config.State, agentProvider, agentModel string) (string, string) {
	prov := strings.TrimSpace(saved.Provider)
	if prov == "" {
		prov = strings.TrimSpace(agentProvider)
	}
	model := strings.TrimSpace(saved.Model)
	if model == "" {
		model = strings.TrimSpace(agentModel)
	}
	if model != "" {
		return prov, model
	}
	firstOf := func(p string) string {
		for _, m := range models[p] {
			if m = strings.TrimSpace(m); m != "" {
				return m
			}
		}
		return ""
	}
	if m := firstOf(prov); m != "" {
		return prov, m
	}
	names := make([]string, 0, len(models))
	for p := range models {
		names = append(names, p)
	}
	sort.Strings(names)
	for _, p := range names {
		if m := firstOf(p); m != "" {
			return p, m
		}
	}
	return prov, ""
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
			// Exact cause (HTTP status/body, timeout, ...) is in
			// res.err; then offer the manual comma-separated entry
			// instead of dead-ending on the failure.
			ap.appendTranscript(fmt.Sprintf("%serror fetching models from %s: %v%s\n", dim, res.baseURL, res.err, reset))
			ap.applyManualModels(res.provName)
			return
		}
		ap.applyFetchedModels(res.provName, res.baseURL, res.fetched)
	case asyncInitialState:
		if res.registry != nil {
			ap.modelRegistry = make(map[string]remoteModelRegistryEntry, len(res.registry.Models))
			for _, e := range res.registry.Models {
				ap.modelRegistry[e.Model] = e
			}
			if ap.remoteSession == nil {
				ap.usageLimit = 0
				ap.usageKey = ""
			}
		}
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
			if res.modelsState.Model != "" {
				ap.remoteActiveModel = res.modelsState.Model
			}
			if ap.remoteActiveModel == "" {
				// Daemon reported no active model: fall back to the
				// first configured model instead of leaving it empty.
				if _, m := startupProviderModel(ap.opts.Models, config.State{Provider: ap.activeProvName}, "", ""); m != "" {
					ap.remoteActiveModel = m
				}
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
					ap.remoteSession = sess
					ap.resetParts()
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
		if res.selModel != "" {
			ap.remoteActiveModel = res.selModel
			ap.usageKey = ""
			ap.usageLimit = 0
			ap.remoteUsage = nil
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
		if res.selModel != "" {
			ap.remoteActiveModel = res.selModel
			ap.usageKey = ""
			ap.usageLimit = 0
			ap.remoteUsage = nil
			ap.appendTranscript(fmt.Sprintf("%sprovider -> %s; model -> %s%s\n\n", dim, res.selProvider, res.selModel, reset))
		} else {
			ap.appendTranscript(fmt.Sprintf("%sprovider -> %s%s\n", dim, res.selProvider, reset))
		}
		// /provider keeps its two-step flow; the unified /models
		// picker already chose provider+model in one step.
		if res.thenPickModel {
			if models := ap.opts.Models[res.selProvider]; len(models) > 0 {
				if mIdx := components.TcellPickOne(ap.sv.Screen, "Select model for "+res.selProvider, models); mIdx >= 0 {
					ap.remoteSetModel(models[mIdx], 0)
				}
			}
		}
	case asyncSessionGet:
		if res.gen == ap.sessionFetchingGen {
			ap.sessionFetching = false
			ap.sessionFetchingGen = 0
		}
		if res.gen != ap.sessionFetchGen {
			return // superseded/invalidated by a finished run
		}
		if res.err != nil {
			// A brand-new TUI session does not exist on the daemon
			// until its first chat/compact: that is not an error
			// worth a transcript line (mirrors the local no-op).
			if ap.pendingRecompose && !strings.Contains(res.err.Error(), "session not found") {
				ap.appendTranscript(fmt.Sprintf("%serror fetching session: %v%s\n\n", dim, res.err, reset))
			}
			ap.pendingRecompose = false
			return
		}
		if res.session != nil {
			ap.remoteSession = res.session
			if ap.remoteSession.ID == ap.sessionID {
				ap.remoteUsage = res.usage
				ap.liveTurnChars = 0
				ap.liveTurnMsgs = 0
				ap.liveTurnImgs = 0
			}
		}
		if ap.pendingRecompose {
			ap.pendingRecompose = false
			if ap.remoteSession != nil && ap.remoteSession.ID == ap.sessionID && len(ap.remoteSession.Messages) > 1 {
				ap.resetParts()
				ap.replaySession(ap.remoteSession)
			}
		}
	case asyncTasksGet:
		ap.remoteTasksFetching = false
		ap.remoteTasksAt = time.Now() // throttle retries as well as polls
		if res.err == nil {
			ap.remoteTasks = res.tasks
		}
	case asyncReasoningGet:
		if res.err != nil {
			ap.appendTranscript(fmt.Sprintf("%serror loading reasoning config: %v%s\n\n", dim, res.err, reset))
			return
		}
		if res.reasoning != nil {
			ap.buildReasoningMenu(*res.reasoning)
		}
	case asyncCapabilitiesGet:
		if res.err != nil {
			ap.appendTranscript(fmt.Sprintf("%serror loading capabilities config: %v%s\n\n", dim, res.err, reset))
			return
		}
		if res.capabilities != nil {
			ap.buildVisionMenu(*res.capabilities)
		}
	case asyncConfigSave:
		if res.err != nil {
			ap.appendTranscript(fmt.Sprintf("%serror saving config: %v%s\n\n", dim, res.err, reset))
			return
		}
		if res.saveMsg != "" {
			ap.appendTranscript(res.saveMsg)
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

// showSessionsPicker renders the /sessions manager from an already
// fetched session list (direct: local store; remote: daemon).
func (ap *app) showSessionsPicker(sessions []*agent.Session) {
	if len(sessions) == 0 {
		ap.appendTranscript(fmt.Sprintf("%sno saved sessions for this directory%s\n\n", dim, reset))
		return
	}
	defer func() {
		ap.lastDrawKey = ""
		ap.sv.Screen.Sync()
	}()

	now := time.Now()
	for len(sessions) > 0 {
		entries := make([]components.SessionEntry, len(sessions))
		byID := make(map[string]*agent.Session, len(sessions))
		for i, s := range sessions {
			dirLabel := shortenHomePath(s.TargetDir)
			group := sessionDateGroup(s.UpdatedAt, now)
			if dirLabel != "" {
				group = dirLabel + " · " + group
			}
			entries[i] = components.SessionEntry{
				ID:        s.ID,
				Name:      s.Name,
				UpdatedAt: s.UpdatedAt.Local().Format("2006-01-02 15:04:05"),
				Group:     group,
				Active:    s.ID == ap.sessionID,
			}
			byID[s.ID] = s
		}

		act := components.TcellManageSessions(ap.sv.Screen, "Sessions (current directory)", entries)
		switch act.Kind {
		case "":
			return
		case "resume":
			resumed := byID[act.ID]
			if resumed == nil {
				return
			}
			if ap.remote == nil {
				ap.opts.Agent.LoadSession(resumed)
			} else {
				// Seed the recompose() cache with the list payload.
				ap.remoteSession = resumed
				ap.remoteUsage = nil
			}
			ap.sessionID = resumed.ID
			ap.resetParts()
			label := resumed.Name
			if label == "" {
				label = resumed.ID
			}
			ap.appendTranscript(fmt.Sprintf("%sresumed: %s  %s%s\n\n", dim, label, resumed.UpdatedAt.Local().Format("2006-01-02 15:04:05"), reset))
			ap.replaySession(resumed)
			return
		case "rename":
			target := byID[act.ID]
			if target == nil {
				continue
			}
			cur := target.Name
			if cur == "" {
				cur = target.ID
			}
			newName, ok := components.TcellField(ap.sv.Screen, "Rename session", "Name: ", cur)
			if !ok {
				continue
			}
			newName = strings.TrimSpace(newName)
			if newName == "" {
				continue
			}
			target.Name = newName
			if ap.remote != nil {
				ctx, cancel := context.WithTimeout(ap.ctx, 10*time.Second)
				err := ap.remote.renameSession(ctx, target.ID, newName)
				cancel()
				if err != nil {
					ap.appendTranscript(fmt.Sprintf("%srename failed: %v%s\n\n", dim, err, reset))
				}
			} else if ap.opts.Store != nil {
				if err := ap.opts.Store.Rename(target.ID, newName); err != nil {
					ap.appendTranscript(fmt.Sprintf("%srename failed: %v%s\n\n", dim, err, reset))
				}
			}
		case "delete":
			ids := act.IDs
			if len(ids) == 0 && act.ID != "" {
				ids = []string{act.ID}
			}
			delSet := make(map[string]bool, len(ids))
			for _, id := range ids {
				delSet[id] = true
				if ap.remote != nil {
					ctx, cancel := context.WithTimeout(ap.ctx, 10*time.Second)
					err := ap.remote.deleteSession(ctx, id)
					cancel()
					if err != nil {
						ap.appendTranscript(fmt.Sprintf("%sdelete failed: %v%s\n\n", dim, err, reset))
					}
				} else if ap.opts.Store != nil {
					if err := ap.opts.Store.Delete(id); err != nil {
						ap.appendTranscript(fmt.Sprintf("%sdelete failed: %v%s\n\n", dim, err, reset))
					}
				}
			}
			kept := sessions[:0]
			for _, s := range sessions {
				if !delSet[s.ID] {
					kept = append(kept, s)
				}
			}
			sessions = kept
		}
	}
	ap.appendTranscript(fmt.Sprintf("%sno saved sessions for this directory%s\n\n", dim, reset))
}

type termItem struct {
	id   int
	name string
	pane *components.TermPane
}

func (ap *app) spawnTerminal() {
	w, h := ap.sv.Screen.Size()
	termW := termSideWidth(w, h)
	if termW < 10 {
		termW = 10
	}
	tp := components.NewTermPane(func() {
		ap.sv.Screen.PostEvent(tcell.NewEventInterrupt(nil))
	})
	if ap.remote != nil {
		tp.Remote = ap.remote.ptyBackend()
	}
	if err := tp.Start(termW-1, h-2); err != nil {
		ap.appendTranscript(fmt.Sprintf("%sfailed to start terminal: %v%s\n\n", ap.theme.Error, err, reset))
		return
	}
	ap.nextTermID++
	ap.termList = append(ap.termList, &termItem{
		id:   ap.nextTermID,
		name: fmt.Sprintf("Terminal %d", ap.nextTermID),
		pane: tp,
	})
	ap.termPane = tp
	ap.termOpen = true
	ap.termFocus = true
}

func (ap *app) openTerminalQuickMenu() {
	buildEntries := func() []components.TermMenuEntry {
		out := make([]components.TermMenuEntry, len(ap.termList))
		for i, it := range ap.termList {
			out[i] = components.TermMenuEntry{
				Name:    it.name,
				Running: it.pane != nil && it.pane.Running(),
				Active:  it.pane == ap.termPane,
			}
		}
		return out
	}
	var m *components.TerminalQuickMenu
	m = &components.TerminalQuickMenu{
		Pos:      components.QuickMenuBelow,
		Entries:  buildEntries(),
		PaneOpen: ap.termOpen,
		OnHide: func() {
			ap.termOpen = false
			ap.termFocus = false
		},
		OnSelect: func(idx int) {
			if idx >= len(ap.termList) {
				ap.spawnTerminal()
				return
			}
			ap.termPane = ap.termList[idx].pane
			ap.termOpen = true
			ap.termFocus = true
		},
		OnKill: func(idx int) {
			if idx < 0 || idx >= len(ap.termList) {
				return
			}
			killed := ap.termList[idx]
			if killed.pane != nil {
				killed.pane.Close()
			}
			ap.termList = append(ap.termList[:idx], ap.termList[idx+1:]...)
			if ap.termPane == killed.pane {
				if len(ap.termList) > 0 {
					ap.termPane = ap.termList[len(ap.termList)-1].pane
				} else {
					ap.termPane = nil
					ap.termOpen = false
					ap.termFocus = false
				}
			}
			m.Entries = buildEntries()
		},
	}
	ap.activeQuick = m
}

func (ap *app) targetRoot() string {
	if ap.opts.Agent != nil && ap.opts.Agent.Registry() != nil {
		for _, t := range ap.opts.Agent.Registry().Targets() {
			if rp, ok := t.(interface{ Root() string }); ok {
				if r := rp.Root(); r != "" {
					return r
				}
			}
		}
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		return wd
	}
	return "."
}

func (ap *app) syncFileQuickMenu() {
	prefix := string(ap.buf[:ap.cursor])
	idx := strings.LastIndex(prefix, "@")
	if idx < 0 || (idx > 0 && prefix[idx-1] != ' ' && prefix[idx-1] != '\n') {
		if _, ok := ap.activeQuick.(*components.FileQuickMenu); ok {
			ap.activeQuick = nil
		}
		return
	}
	query := prefix[idx+1:]
	if strings.ContainsAny(query, " \t\n") {
		if _, ok := ap.activeQuick.(*components.FileQuickMenu); ok {
			ap.activeQuick = nil
		}
		return
	}
	if fm, ok := ap.activeQuick.(*components.FileQuickMenu); ok {
		fm.Query = query
		return
	}
	var fm *components.FileQuickMenu
	if ap.remote != nil {
		ctx, cancel := context.WithTimeout(ap.ctx, 5*time.Second)
		files, err := ap.remote.listFiles(ctx, "", 1000)
		cancel()
		if err == nil {
			fm = &components.FileQuickMenu{
				Pos:        components.QuickMenuBelow,
				MaxVisible: 8,
				Entries:    files,
			}
		}
	}
	if fm == nil {
		fm = components.NewFileQuickMenu(ap.targetRoot(), components.QuickMenuBelow)
	}
	fm.Query = query
	fm.OnSelect = func(entry components.FileEntry) {
		curPrefix := string(ap.buf[:ap.cursor])
		atIdx := strings.LastIndex(curPrefix, "@")
		if atIdx >= 0 {
			bubble := []rune(fmt.Sprintf("[file: %s] ", entry.Path))
			before := []rune(curPrefix[:atIdx])
			afterRunes := ap.buf[ap.cursor:]
			ap.buf = append(before, append(bubble, afterRunes...)...)
			ap.cursor = len(before) + len(bubble)
		}
		ap.activeQuick = nil
	}
	fm.OnCancel = func() {
		ap.activeQuick = nil
	}
	ap.activeQuick = fm
}

type mentionSpec struct {
	Prefix string
	Label  string
}

var defaultMentionSpecs = []mentionSpec{
	{Prefix: "[file: ", Label: "User mentioned file"},
}

var defaultMentionPrefixes = []string{"[file: "}

func (ap *app) deleteFileTagAtCursor() bool {
	prefix := string(ap.buf[:ap.cursor])
	trimmed := strings.TrimSuffix(prefix, " ")
	if !strings.HasSuffix(trimmed, "]") {
		return false
	}
	bestStart := -1
	for _, p := range defaultMentionPrefixes {
		if idx := strings.LastIndex(trimmed, p); idx > bestStart {
			bestStart = idx
		}
	}
	if bestStart < 0 {
		return false
	}
	if strings.IndexByte(trimmed[bestStart:len(trimmed)-1], ']') >= 0 {
		return false
	}
	before := []rune(prefix[:bestStart])
	after := ap.buf[ap.cursor:]
	ap.buf = append(before, after...)
	ap.cursor = len(before)
	return true
}

func pillRuneMask(rs []rune, prefixes []string) []bool {
	mask := make([]bool, len(rs))
	s := string(rs)
	for _, p := range prefixes {
		off := 0
		for {
			start := strings.Index(s[off:], p)
			if start < 0 {
				break
			}
			absStart := off + start
			endRel := strings.IndexByte(s[absStart:], ']')
			if endRel < 0 {
				break
			}
			absEnd := absStart + endRel + 1
			rStart := len([]rune(s[:absStart]))
			rEnd := len([]rune(s[:absEnd]))
			for i := rStart; i < rEnd && i < len(mask); i++ {
				mask[i] = true
			}
			off = absEnd
		}
	}
	return mask
}

// expandMentionNotifications appends one <system-notification> per
// [kind: ...] UI pill so the model receives each mentioned item separately.
func expandMentionNotifications(val string) string {
	var notes []string
	for _, spec := range defaultMentionSpecs {
		rest := val
		for {
			start := strings.Index(rest, spec.Prefix)
			if start < 0 {
				break
			}
			rest = rest[start+len(spec.Prefix):]
			end := strings.IndexByte(rest, ']')
			if end < 0 {
				break
			}
			name := strings.TrimSpace(rest[:end])
			if name != "" {
				notes = append(notes, fmt.Sprintf("<system-notification>%s: %s</system-notification>", spec.Label, name))
			}
			rest = rest[end+1:]
		}
	}
	if len(notes) == 0 {
		return val
	}
	return val + "\n\n" + strings.Join(notes, "\n")
}

func shortenHomePath(p string) string {
	if p == "" {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if p == home {
			return "~"
		}
		if strings.HasPrefix(p, home+string(filepath.Separator)) {
			return "~" + p[len(home):]
		}
	}
	return p
}

func sessionDateGroup(t, now time.Time) string {
	lt := t.Local()
	ln := now.Local()
	y1, m1, d1 := lt.Date()
	y2, m2, d2 := ln.Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return "Today"
	}
	yd := ln.AddDate(0, 0, -1)
	yy, ym, yday := yd.Date()
	if y1 == yy && m1 == ym && d1 == yday {
		return "Yesterday"
	}
	if ln.Sub(lt) < 7*24*time.Hour {
		return "This Week"
	}
	return lt.Format("2006-01")
}

// parseCommaSeparatedModels parses a manual "a, b, c" model entry:
// trims whitespace, drops empties, de-duplicates preserving order.
func parseCommaSeparatedModels(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range strings.Split(raw, ",") {
		if m = strings.TrimSpace(m); m == "" || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}

// promptManualModels asks for a comma-separated model list (the
// fallback when fetching fails or returns nothing). Returns nil on
// cancel/no screen.
func (ap *app) promptManualModels(title string) []string {
	if ap.sv == nil || ap.sv.Screen == nil {
		return nil
	}
	raw, ok := components.TcellField(ap.sv.Screen, title, "Models (comma-separated): ", "")
	if !ok {
		return nil
	}
	return parseCommaSeparatedModels(raw)
}

// applyManualModels is the manual-entry fallback for a failed fetch:
// prompt for models (all pre-checked) and persist the choice.
func (ap *app) applyManualModels(provName string) {
	manual := ap.promptManualModels(provName + " (fetch failed — enter models manually)")
	if len(manual) > 0 {
		ap.pickAndPersistModels(provName, manual, true)
	}
}

// applyFetchedModels is the continuation of /models -> Fetch / manage:
// multi-select from the fetched list and persist the choice. An empty
// fetch result falls back to manual entry.
func (ap *app) applyFetchedModels(provName, baseURL string, fetched []string) {
	if len(fetched) == 0 {
		ap.appendTranscript(fmt.Sprintf("%sno models returned by %s%s\n", dim, baseURL, reset))
		ap.applyManualModels(provName)
		return
	}
	ap.pickAndPersistModels(provName, fetched, false)
}

// pickAndPersistModels multi-selects from candidates (pre-checking the
// existing configured models, or all candidates for manual entry) and
// persists the picked list, activating its first entry.
func (ap *app) pickAndPersistModels(provName string, candidates []string, preselectAll bool) {
	pre := make(map[string]bool)
	if preselectAll {
		for _, m := range candidates {
			pre[m] = true
		}
	} else {
		for _, m := range ap.opts.Models[provName] {
			pre[m] = true
		}
	}
	picked := components.TcellPickMany(ap.sv.Screen, "Select models", candidates, pre)
	if len(picked) == 0 {
		return
	}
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
	ap.opts.Agent.SetModel(picked[0])
	_ = config.SaveState(config.State{Provider: provName, Model: picked[0]})
	ap.appendTranscript(fmt.Sprintf("%ssaved %d model(s); active -> %s%s\n\n", dim, len(picked), picked[0], reset))
}

// finishAddProvider is the continuation of /provider -> + Add new
// after the asynchronous model fetch completes.
func (ap *app) finishAddProvider(res asyncResult) {
	add := res.add
	fetched := res.fetched
	if res.createErr != nil {
		ap.appendTranscript(fmt.Sprintf("%serror creating provider %s: %v%s\n", dim, add.name, res.createErr, reset))
	}
	if res.err != nil || len(fetched) == 0 {
		// Surface WHY auto-fetch failed (previously silent: the user
		// just landed on a manual-entry prompt with no explanation).
		if res.err != nil {
			ap.appendTranscript(fmt.Sprintf("%serror fetching models from %s: %v%s\n", dim, add.base, res.err, reset))
		} else {
			ap.appendTranscript(fmt.Sprintf("%sno models returned by %s%s\n", dim, add.base, reset))
		}
		fetched = append(fetched, ap.promptManualModels(add.name+" (fetch failed — enter models manually)")...)
	} else if picked := components.TcellPickMany(ap.sv.Screen, "Select models", fetched, nil); len(picked) > 0 {
		fetched = picked
	}
	if len(fetched) > 0 {
		ap.opts.Models[add.name] = fetched
		_ = config.SaveModels(ap.opts.Models)
	}
	ap.activateProvider(add.name, add.contextTokens)
}

// modelBadges returns compact capability badges for one model row.
// A cached/fetched registry entry (remote mode) is authoritative;
// otherwise only explicit local overrides are badged: [vl] when
// capabilities.json marks the model multimodal, [reason:<effort>]
// when a reasoning rule is enabled with an effort, and the resolved
// context size ([128k]) when context.json sets one (model, else
// provider, else default).
func modelBadges(provider, model string, reg *remoteModelRegistryEntry, caps config.CapabilitiesConfig, reasoning config.ReasoningConfig, ctxCfg config.ContextConfig) []string {
	var badges []string
	if reg != nil {
		if reg.Multimodal {
			badges = append(badges, "vl")
		}
		if reg.Reasoning.Enabled && reg.Reasoning.Effort != "" {
			badges = append(badges, "reason:"+reg.Reasoning.Effort)
		}
		if reg.ContextTokens > 0 {
			badges = append(badges, formatTokenCount(reg.ContextTokens))
		}
		return badges
	}
	if cap, ok := caps.Models[model]; ok && cap.Multimodal {
		badges = append(badges, "vl")
	}
	if effort, _, enabled := reasoning.Resolve(provider, model); enabled && effort != "" {
		badges = append(badges, "reason:"+effort)
	}
	ctxTokens := 0
	if mc, ok := ctxCfg.Models[model]; ok && mc.Context > 0 {
		ctxTokens = mc.Context
	} else if v, ok := ctxCfg.Providers[provider]; ok && v > 0 {
		ctxTokens = v
	} else if ctxCfg.DefaultContext > 0 {
		ctxTokens = ctxCfg.DefaultContext
	}
	if ctxTokens > 0 {
		badges = append(badges, formatTokenCount(ctxTokens))
	}
	return badges
}

// buildModelPickerEntries is the pure core of the unified /models
// picker: configured models grouped by provider (active provider
// first, the rest sorted), capability badges on each row, a fetch /
// manage action per custom provider, and "+ Add provider..." last.
func buildModelPickerEntries(models config.ModelsConfig, custom map[string]config.CustomProvider, activeProv, activeModel string, registry map[string]remoteModelRegistryEntry, caps config.CapabilitiesConfig, reasoning config.ReasoningConfig, ctxCfg config.ContextConfig) []components.ModelPickerEntry {
	provSet := map[string]bool{activeProv: true}
	for p := range models {
		provSet[p] = true
	}
	for p := range custom {
		provSet[p] = true
	}
	providers := make([]string, 0, len(provSet))
	for p := range provSet {
		if p != "" {
			providers = append(providers, p)
		}
	}
	sort.Strings(providers)
	// Active provider first, the rest stay sorted.
	for i, p := range providers {
		if p == activeProv && i > 0 {
			providers = append([]string{activeProv}, append(providers[:i], providers[i+1:]...)...)
			break
		}
	}

	var entries []components.ModelPickerEntry
	for _, prov := range providers {
		entries = append(entries, components.ModelPickerEntry{Provider: prov, Label: prov, Header: true})
		if _, isCustom := custom[prov]; isCustom {
			entries = append(entries, components.ModelPickerEntry{Provider: prov, Label: "Fetch / manage models…", FetchModels: true})
		}
		for _, model := range models[prov] {
			model = strings.TrimSpace(model)
			if model == "" {
				continue
			}
			var reg *remoteModelRegistryEntry
			if e, ok := registry[model]; ok {
				reg = &e
			}
			label := model
			if badges := modelBadges(prov, model, reg, caps, reasoning, ctxCfg); len(badges) > 0 {
				label += " [" + strings.Join(badges, "] [") + "]"
			}
			entries = append(entries, components.ModelPickerEntry{
				Provider: prov,
				Model:    model,
				Label:    label,
				Active:   prov == activeProv && model == activeModel,
			})
		}
	}
	entries = append(entries, components.ModelPickerEntry{Label: "+ Add provider...", AddProvider: true})
	return entries
}

// buildModelPickerEntries loads the local capability configs and
// builds the unified picker entries for this app (cached daemon
// registry preferred for badges when present).
func (ap *app) buildModelPickerEntries() []components.ModelPickerEntry {
	caps, _ := config.LoadCapabilities()
	reasoningCfg, _ := config.LoadReasoningConfig()
	ctxCfg, _ := config.LoadContextConfig()
	return buildModelPickerEntries(ap.opts.Models, ap.customProviders, ap.activeProvName, ap.activeModelName(), ap.modelRegistry, caps, reasoningCfg, ctxCfg)
}

// buildProvider constructs the LLM provider for a configured name
// (custom providers from providers.json, builtins via the registry),
// failing loudly on an unexpanded {ENV_VAR} API key.
func (ap *app) buildProvider(name string) (llm.Provider, error) {
	if cp, ok := ap.customProviders[name]; ok {
		if missing := config.UnsetEnvVars(cp.APIKey); len(missing) > 0 {
			return nil, fmt.Errorf("env var %s is not set", missing[0])
		}
		rk, rb := config.ExpandEnvVars(cp.APIKey), config.ExpandEnvVars(cp.BaseURL)
		if cp.Kind == "anthropic" {
			return llm.NewAnthropicProvider(rk, rb), nil
		}
		return llm.NewOpenAIProvider(rk, rb), nil
	}
	return llm.NewProvider(name, os.Getenv("SAKI_API_KEY"), ap.opts.BaseURL)
}

// switchToModel activates provider+model in one step: via the daemon
// (ap.remote.switchProvider, which persists state.json daemon-side)
// in remote mode, or locally (SetProvider/SetModel + SaveState).
func (ap *app) switchToModel(provider, model string) {
	if strings.TrimSpace(provider) == "" || strings.TrimSpace(model) == "" {
		ap.appendTranscript(fmt.Sprintf("%serror: no provider/model to switch to%s\n\n", dim, reset))
		return
	}
	if ap.remote != nil {
		go func() {
			ctx, cancel := context.WithTimeout(ap.ctx, 30*time.Second)
			defer cancel()
			err := ap.remote.switchProvider(ctx, provider, model)
			select {
			case ap.asyncCh <- asyncResult{kind: asyncSwitchProvider, selProvider: provider, selModel: model, err: err}:
			case <-ap.ctx.Done():
			}
		}()
		return
	}
	newProv, err := ap.buildProvider(provider)
	if err != nil {
		ap.appendTranscript(fmt.Sprintf("%serror: %v%s\n\n", dim, err, reset))
		return
	}
	ap.opts.Agent.SetProvider(newProv, model)
	ap.activeProvName = provider
	if serr := config.SaveState(config.State{Provider: provider, Model: model}); serr != nil {
		ap.appendTranscript(fmt.Sprintf("%swarning: saving state: %v%s\n", dim, serr, reset))
	}
	ap.appendTranscript(fmt.Sprintf("%sprovider -> %s; model -> %s%s\n\n", dim, provider, model, reset))
}

// pickModel is the unified /models picker: every configured model,
// grouped by provider (active marked *, capability badges shown),
// switching provider+model in one step, with "+ Add provider..." at
// the bottom (the /provider flow remains available too).
func (ap *app) pickModel() {
	entries := ap.buildModelPickerEntries()
	idx, action := components.TcellPickModelAction(ap.sv.Screen, "Select model", entries)
	if idx < 0 || idx >= len(entries) {
		return
	}
	e := entries[idx]
	if action == "edit" && e.Model != "" {
		ap.editModelCapabilities(e.Model, entries)
		return
	}
	switch {
	case e.AddProvider:
		ap.pickProviderAddNew()
	case e.FetchModels:
		cp := ap.customProviders[e.Provider]
		// Async: the fetch runs off-loop (via the daemon when
		// ServerURL is set); applyFetchedModels continues here.
		ap.startFetchModels(e.Provider, config.ExpandEnvVars(cp.BaseURL), config.ExpandEnvVars(cp.APIKey), nil)
	case e.Header:
		// Picker never returns headers; defensive no-op.
	default:
		ap.switchToModel(e.Provider, e.Model)
	}
}

func (ap *app) editModelCapabilities(model string, entries []components.ModelPickerEntry) {
	rcfg, _ := config.LoadReasoningConfig()
	ccfg, _ := config.LoadCapabilities()
	xCfg, _ := config.LoadContextConfig()

	rRule := rcfg.Models[model]
	multimodal := ccfg.IsMultimodal(model)
	ctxTokens := xCfg.Models[model].Context
	if re, ok := ap.modelRegistry[model]; ok {
		rRule = re.Reasoning
		multimodal = re.Multimodal
		ctxTokens = re.ContextTokens
	}

	for {
		visionStr := "off"
		if multimodal {
			visionStr = "on"
		}
		reasonStr := "off"
		if rRule.Enabled {
			reasonStr = "on"
			if rRule.Effort != "" {
				reasonStr = rRule.Effort
			}
		}
		ctxStr := "default (65K)"
		if ctxTokens > 0 {
			ctxStr = formatTokenCount(ctxTokens)
		}
		choice := components.TcellPickOne(ap.sv.Screen, "Edit model: "+model, []string{
			fmt.Sprintf("Context window : %s", ctxStr),
			fmt.Sprintf("Vision         : %s", visionStr),
			fmt.Sprintf("Reasoning      : %s", reasonStr),
			"Copy from another model…",
			"Save & apply",
		})
		switch choice {
		case 0:
			raw, ok := components.TcellField(ap.sv.Screen, "Context window", "Tokens (e.g. 65K, 128K, 1M): ", ctxStr)
			if ok {
				if n, err := config.ParseContextSize(strings.TrimSpace(raw)); err == nil {
					ctxTokens = n
				}
			}
		case 1:
			multimodal = !multimodal
		case 2:
			levels := rRule.EffectiveLevels()
			opts := append([]string{"off"}, levels...)
			li := components.TcellPickOne(ap.sv.Screen, "Reasoning effort", opts)
			if li == 0 {
				rRule.Enabled = false
				rRule.Effort = ""
			} else if li > 0 {
				rRule.Enabled = true
				rRule.Effort = opts[li]
			}
		case 3:
			var others []string
			seen := map[string]bool{model: true}
			for _, e := range entries {
				if e.Header || e.AddProvider || e.FetchModels || e.Model == "" || seen[e.Model] {
					continue
				}
				seen[e.Model] = true
				others = append(others, e.Model)
			}
			sort.Strings(others)
			if len(others) == 0 {
				continue
			}
			si := components.TcellPickOne(ap.sv.Screen, "Copy settings from", others)
			if si < 0 {
				continue
			}
			src := others[si]
			rRule = rcfg.Models[src]
			multimodal = ccfg.IsMultimodal(src)
			ctxTokens = xCfg.Models[src].Context
			if re, ok := ap.modelRegistry[src]; ok {
				rRule = re.Reasoning
				multimodal = re.Multimodal
				ctxTokens = re.ContextTokens
			}
		case 4:
			entry := remoteModelRegistryEntry{
				Model:         model,
				Reasoning:     rRule,
				Multimodal:    multimodal,
				ContextTokens: ctxTokens,
			}
			if ap.remote != nil {
				ctx, cancel := context.WithTimeout(ap.ctx, 10*time.Second)
				updated, err := ap.remote.postModelRegistry(ctx, []remoteModelRegistryEntry{entry})
				cancel()
				if err != nil {
					ap.appendTranscript(fmt.Sprintf("%serror saving model %s: %v%s\n\n", dim, model, err, reset))
					return
				}
				if updated != nil {
					if ap.modelRegistry == nil {
						ap.modelRegistry = map[string]remoteModelRegistryEntry{}
					}
					for _, re := range updated.Models {
						ap.modelRegistry[re.Model] = re
					}
				}
			} else {
				rcfg.Models[model] = rRule
				_ = config.SaveReasoningConfig(rcfg)
				ccfg.Models[model] = config.ModelCapability{Multimodal: multimodal}
				_ = config.SaveCapabilities(ccfg)
				if ctxTokens > 0 {
					mc := xCfg.Models[model]
					mc.Context = ctxTokens
					xCfg.Models[model] = mc
					_ = config.SaveContextConfig(xCfg)
				}
				if model == ap.opts.Agent.Model() {
					if rRule.Enabled && rRule.Effort != "" {
						ap.opts.Agent.SetReasoningEffort(rRule.Effort)
					} else {
						ap.opts.Agent.SetReasoningEffort("")
					}
				}
			}
			ap.appendTranscript(fmt.Sprintf("  %s·%s Updated %s%s%s\n", ap.theme.Dim, reset, ap.theme.Accent, model, reset))
			return
		default:
			return
		}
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
	menu := append(append([]string(nil), providers...), "+ Add new")
	idx, action := components.TcellPickProvider(ap.sv.Screen, "Select provider", menu, ap.activeProvName)
	if idx < 0 {
		return
	}
	if idx == len(providers) {
		ap.pickProviderAddNew()
		return
	}
	chosen := providers[idx]
	if action == "edit" {
		if _, ok := ap.customProviders[chosen]; ok {
			ap.pickProviderEdit(chosen)
			return
		}
	}
	ap.activateProvider(chosen, 0)
}

// pickProviderAddNew runs the "+ Add new provider" flow: the
// single-screen provider form (components.TcellProviderForm), shared
// by /provider and the /models picker's trailing "+ Add provider..."
// entry. This replaces the old sequential multi-popup wizard (one
// TcellField per attribute, plus a catalog picker before it); catalog
// presets can still be typed into the blank form by hand. Field
// validation (non-empty Name/Base URL, unset {ENV_VAR} API keys,
// context-window parsing) happens inline in the form; saving then
// continues into the same async create/fetch flow as before.
func (ap *app) pickProviderAddNew() {
	ap.showProviderForm("Add provider", components.ProviderFormValues{Kind: "openai"}, "")
}

// pickProviderEdit opens the same single-screen form prefilled with an
// existing custom provider's settings (from /provider's
// "Edit provider: …" entries). Saving it runs the same
// create/fetch/activate flow as adding a new provider; renaming the
// provider in the form drops the old custom-provider entry.
func (ap *app) pickProviderEdit(name string) {
	cp, ok := ap.customProviders[name]
	if !ok {
		return
	}
	initial := components.ProviderFormValues{
		Name:    cp.Name,
		Kind:    cp.Kind,
		BaseURL: cp.BaseURL,
		APIKey:  cp.APIKey,
	}
	// Pre-fill a previously configured context window (the form
	// renders ContextTokens when ContextWindow text is empty).
	if cfg, _ := config.LoadContextConfig(); cfg.Providers != nil {
		if tokens, ok := cfg.Providers[name]; ok {
			initial.ContextTokens = tokens
		}
	}
	ap.showProviderForm("Edit provider", initial, name)
}

// showProviderForm drives the provider form and, on a valid submit,
// persists the provider (providers.json + per-provider context) and
// kicks off the existing asynchronous create/fetch flow
// (startFetchModels -> finishAddProvider, which handles both the
// daemon/ap.remote path and the direct in-process fallback). A
// persistence failure re-opens the form with the error shown inline;
// Esc/Cancel saves nothing. editName is the original provider name
// when editing ("" when adding).
func (ap *app) showProviderForm(title string, initial components.ProviderFormValues, editName string) {
	if ap.sv == nil || ap.sv.Screen == nil {
		return
	}
	values := initial
	var saveErr string
	for {
		v, ok := components.TcellProviderFormWithTitle(ap.sv.Screen, title, values, saveErr)
		if !ok {
			return // cancelled: nothing saved, no fetch started
		}
		name, base, key := strings.TrimSpace(v.Name), strings.TrimSpace(v.BaseURL), strings.TrimSpace(v.APIKey)
		kind := strings.ToLower(strings.TrimSpace(v.Kind))
		if kind == "" {
			kind = "openai"
		}
		contextTokens := v.ContextTokens
		// Editing a provider whose existing context window is
		// unknown (cannot happen for a locally configured one,
		// but can in ap.remote mode where context.json lives on
		// the daemon): leaving the field blank must not clobber
		// the stored entry with the 65K new-provider default.
		if editName != "" && strings.TrimSpace(v.ContextWindow) == "" && initial.ContextTokens == 0 {
			contextTokens = 0
		}
		// Defensive re-validation (the form already validates
		// inline): never save — or fetch with — an unset
		// {ENV_VAR} placeholder as a literal bearer token.
		if name == "" || base == "" {
			saveErr = "Name and Base URL are required"
			values = v
			continue
		}
		if missing := config.UnsetEnvVars(key); len(missing) > 0 {
			saveErr = fmt.Sprintf("env var %s is not set", missing[0])
			values = v
			continue
		}
		if ap.customProviders == nil {
			ap.customProviders = map[string]config.CustomProvider{}
		}
		prev, hadPrev := ap.customProviders[name]
		var prevEdited config.CustomProvider
		var hadEdited bool
		if editName != "" && editName != name {
			prevEdited, hadEdited = ap.customProviders[editName]
			delete(ap.customProviders, editName)
		}
		ap.customProviders[name] = config.CustomProvider{Name: name, Kind: kind, BaseURL: base, APIKey: key}
		if err := config.SaveProviders(ap.customProviders); err != nil {
			// Roll the in-memory map back to match disk, then
			// re-show the form with the failure inline.
			if hadPrev {
				ap.customProviders[name] = prev
			} else {
				delete(ap.customProviders, name)
			}
			if editName != "" && editName != name && hadEdited {
				ap.customProviders[editName] = prevEdited
			}
			saveErr = fmt.Sprintf("error saving provider %s: %v", name, err)
			ap.appendTranscript(fmt.Sprintf("%serror saving provider %s: %v%s\n\n", dim, name, err, reset))
			values = v
			continue
		}
		if contextTokens > 0 {
			if err := config.SetProviderContext(name, contextTokens); err != nil {
				saveErr = fmt.Sprintf("error saving context window for %s: %v", name, err)
				ap.appendTranscript(fmt.Sprintf("%serror saving context window for %s: %v%s\n\n", dim, name, err, reset))
				values = v
				continue
			}
		}

		// Fetch models off the UI thread; finishAddProvider
		// continues this flow when the result arrives (daemon
		// create+fetch when ServerURL/ap.remote is set, direct
		// fetch otherwise), surfacing create/fetch failures in
		// the transcript with the manual-entry fallback.
		ap.startFetchModels(name, config.ExpandEnvVars(base), config.ExpandEnvVars(key),
			&pendingAddProvider{name: name, kind: kind, base: base, key: key, contextTokens: contextTokens})
		return
	}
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
			ap.appendTranscript(fmt.Sprintf("%scontext -> %d tokens (auto-compaction at 93%%)%s\n", dim, contextTokens, reset))
		}
		go func() {
			ctx, cancel := context.WithTimeout(ap.ctx, 30*time.Second)
			defer cancel()
			err := ap.remote.switchProvider(ctx, chosenProv, def)
			select {
			case ap.asyncCh <- asyncResult{kind: asyncSwitchProvider, selProvider: chosenProv, selModel: def, err: err, thenPickModel: true}:
			case <-ap.ctx.Done():
			}
		}()
		return
	}
	a := ap.opts.Agent
	newProv, err := ap.buildProvider(chosenProv)
	if err != nil {
		ap.appendTranscript(fmt.Sprintf("%serror: %v%s\n\n", dim, err, reset))
		return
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

func (ap *app) setOutsideWriteQuickMenu(req outsideAskRequest) {
	resp := req.resp
	body := []string{req.path}
	if strings.TrimSpace(req.preview) != "" {
		body = append(body, "")
		body = append(body, strings.Split(req.preview, "\n")...)
	}
	ap.activePopup = &components.PopupBubble{
		Title:    "Outside workspace write",
		Body:     body,
		Align:    components.AlignRight,
		MaxWidth: 68,
		Index:    1, // safe default: No
		Buttons: []components.PopupButton{
			{Label: "Yes", Action: "allow_once", Primary: true},
			{Label: "No", Action: "deny_once"},
			{Label: "Always allow", Action: "allow_always"},
			{Label: "Always deny", Action: "deny_always"},
		},
		OnAction: func(action string) {
			if action == "" {
				action = "deny_once"
			}
			dec := target.OutsideWriteDecision(action)
			label := action
			for i, a := range components.OutsideWriteOptionActions {
				if a == action {
					label = components.OutsideWriteOptions[i]
					break
				}
			}
			ap.appendTranscript(fmt.Sprintf("%soutside write %s -> %s%s\n", dim, req.path, label, reset))
			if req.hilID != "" && ap.remote != nil {
				go func(id, d string) {
					ctx, cancel := context.WithTimeout(ap.ctx, 10*time.Second)
					defer cancel()
					_ = ap.remote.answerHIL(ctx, id, d)
				}(req.hilID, action)
			}
			if resp != nil {
				select {
				case resp <- dec:
				default:
				}
			}
		},
	}
}

// requestOutsideApproval implements target.OutsideWriteApprover: it hands
// the request to the UI loop (which shows the OutsideWriteQuickMenu under
// the chatbox) and blocks the agent goroutine until the human answers or
// the run is cancelled (deny-once on cancellation).
func (ap *app) requestOutsideApproval(ctx context.Context, absPath string) target.OutsideWriteDecision {
	resp := make(chan target.OutsideWriteDecision, 1)
	select {
	case ap.outsideAsks <- outsideAskRequest{path: absPath, preview: target.WritePreviewFromContext(ctx), resp: resp}:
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
		ap.appendTranscript(fmt.Sprintf("%scompaction unavailable while a run is active — auto-compaction triggers at 93%% of context%s\n\n", dim, reset))
		return
	}
	if ap.remote != nil {
		// Daemon-client mode: agent.Compact runs on the daemon;
		// its streamed events arrive through compactSession and
		// the usual agentEvents/agentDone plumbing.
		ap.running = true
		ap.runErrShown = false
		ap.userCancelled = false
		ap.statusMsg = "compacting"
		ap.streamBuf.Reset()
		ctx, cancel := context.WithCancel(ap.ctx)
		ap.runCancel = cancel
		sid := ap.sessionID
		go func() {
			defer cancel()
			res, err := ap.remote.compactSession(ctx, sid, func(ev agent.Event) {
				agentEvents <- agentEvMsg{ev: ev}
			})
			switch {
			case err != nil:
				agentEvents <- agentEvMsg{ev: agent.Event{Type: "error", Error: "compaction: " + err.Error()}}
			case res != nil && !res.Did:
				agentEvents <- agentEvMsg{ev: agent.Event{Type: "compact_noop", Content: fmt.Sprintf("nothing to compact yet — using ~%d of %d tokens (%.0f%%; auto-compaction at 93%%)", res.Usage.Used, res.Usage.Limit, res.Usage.Ratio*100)}}
			}
			agentDone <- err
		}()
		return
	}
	sess := ap.opts.Agent.GetOrCreateSession(ap.sessionID)
	ap.running = true
	ap.runErrShown = false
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
			agentEvents <- agentEvMsg{ev: agent.Event{Type: "compact_noop", Content: fmt.Sprintf("nothing to compact yet — using ~%d of %d tokens (%.0f%%; auto-compaction at 93%%)", used, limit, ratio*100)}}
		}
		agentDone <- err
	}()
}

func (ap *app) editVision() {
	if ap.remote != nil {
		// Daemon owns capabilities.json: fetch it async, then open
		// the same menu from the fetched config (asyncCapabilitiesGet).
		go func() {
			ctx, cancel := context.WithTimeout(ap.ctx, 30*time.Second)
			defer cancel()
			cfg, err := ap.remote.getCapabilities(ctx)
			select {
			case ap.asyncCh <- asyncResult{kind: asyncCapabilitiesGet, capabilities: cfg, err: err}:
			case <-ap.ctx.Done():
			}
		}()
		return
	}
	cfg, _ := config.LoadCapabilities()
	ap.buildVisionMenu(cfg)
}

func (ap *app) buildVisionMenu(cfg config.CapabilitiesConfig) {
	if cfg.Models == nil {
		cfg.Models = map[string]config.ModelCapability{}
	}
	model := ap.activeModelName()
	ap.activeQuick = &components.VisionQuickMenu{
		Pos:     components.QuickMenuBelow,
		Model:   model,
		Enabled: cfg.IsMultimodal(model),
		OnAction: func(action string, q *components.VisionQuickMenu) {
			if action == "save" {
				cfg.Models[model] = config.ModelCapability{Multimodal: q.Enabled}
				status := "off"
				if q.Enabled {
					status = "on"
				}
				msg := fmt.Sprintf("%svision -> %s (%s)%s\n\n", dim, status, model, reset)
				if ap.remote != nil {
					saved := cfg
					go func() {
						ctx, cancel := context.WithTimeout(ap.ctx, 30*time.Second)
						defer cancel()
						_, err := ap.remote.postCapabilities(ctx, saved)
						select {
						case ap.asyncCh <- asyncResult{kind: asyncConfigSave, saveMsg: msg, err: err}:
						case <-ap.ctx.Done():
						}
					}()
					return
				}
				_ = config.SaveCapabilities(cfg)
				ap.appendTranscript(msg)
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
	if ap.remote != nil {
		// Daemon owns reasoning.json: fetch it async, then open
		// the same menu from the fetched config (asyncReasoningGet).
		go func() {
			ctx, cancel := context.WithTimeout(ap.ctx, 30*time.Second)
			defer cancel()
			cfg, err := ap.remote.getReasoning(ctx)
			select {
			case ap.asyncCh <- asyncResult{kind: asyncReasoningGet, reasoning: cfg, err: err}:
			case <-ap.ctx.Done():
			}
		}()
		return
	}
	cfg, _ := config.LoadReasoningConfig()
	ap.buildReasoningMenu(cfg)
}

func (ap *app) buildReasoningMenu(cfg config.ReasoningConfig) {
	if cfg.Models == nil {
		cfg.Models = map[string]config.ReasoningRule{}
	}
	if cfg.Providers == nil {
		cfg.Providers = map[string]config.ReasoningRule{}
	}
	model := ap.activeModelName()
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
					var msg string
					if eff, _, enabled := cfg.Resolve(prov, model); enabled && eff != "" {
						msg = fmt.Sprintf("%sreasoning -> %s%s\n\n", dim, eff, reset)
						if ap.remote == nil {
							ap.opts.Agent.SetReasoningEffort(eff)
						}
					} else {
						msg = fmt.Sprintf("%sreasoning -> default%s\n\n", dim, reset)
						if ap.remote == nil {
							ap.opts.Agent.SetReasoningEffort("")
						}
					}
					if ap.remote != nil {
						// Daemon saves reasoning.json and hot-applies
						// the effort to its own agent (POST /v1/reasoning).
						saved := cfg
						go func() {
							ctx, cancel := context.WithTimeout(ap.ctx, 30*time.Second)
							defer cancel()
							_, err := ap.remote.postReasoning(ctx, saved)
							select {
							case ap.asyncCh <- asyncResult{kind: asyncConfigSave, saveMsg: msg, err: err}:
							case <-ap.ctx.Done():
							}
						}()
						return
					}
					_ = config.SaveReasoningConfig(cfg)
					ap.appendTranscript(msg)
				}
			},
		}
	}
	ap.activeQuick = build()
}

func (ap *app) recompose() {
	if ap.remote != nil && ap.running {
		// Mid-run the cached session lags the streamed transcript;
		// defer the replay until agentDone refetches the settled copy.
		ap.pendingRecompose = true
		return
	}
	if ap.remote != nil {
		// Daemon-client mode: replay from the last fetched session
		// (getSession); fetch async when the cache is cold/stale —
		// handleAsyncResult replays once it lands. Never touches
		// the local (dummy) agent or reads config files here.
		if ap.remoteSession != nil && ap.remoteSession.ID == ap.sessionID {
			if len(ap.remoteSession.Messages) <= 1 {
				return
			}
			ap.resetParts()
			ap.replaySession(ap.remoteSession)
			return
		}
		ap.pendingRecompose = true
		ap.startSessionFetch()
		return
	}
	sess := ap.opts.Agent.GetOrCreateSession(ap.sessionID)
	if len(sess.Messages) <= 1 {
		return
	}
	ap.resetParts()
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
	if sess.Plan != nil && len(sess.Plan.Steps) > 0 {
		ap.activePlan = sess.Plan
		ap.appendTranscript(ap.formatPlanCreated(sess.Plan))
	}
	for i, m := range sess.Messages {
		if !compactionShown && i >= sess.Compaction.FromIndex {
			ap.appendTranscript(ap.compactionBlockString(sess.Compaction.Summary, compactionW, true) + "\n\n")
			compactionShown = true
		}
		switch m.Role {
		case llm.RoleUser:
			if strings.HasPrefix(strings.TrimSpace(m.Content), "<system ") {
				if line := ap.formatWakeNotification(m.Content); line != "" {
					ap.appendTranscript(line)
				}
				continue
			}
			ap.appendTranscript(ap.formatUserBlock(m.Content))
		case llm.RoleAssistant:
			simplified := ap.toolVerbosity() == "simplified"
			if m.Reasoning != "" {
				ap.turnThoughts++
				if !simplified {
					ap.appendReasoningBlock(m.Reasoning, 0)
				}
			}
			for _, tc := range m.ToolCalls {
				if tc.Name == "finish_response" && m.Content == "" {
					var p struct {
						Text string `json:"text"`
					}
					if err := json.Unmarshal(tc.Arguments, &p); err == nil && p.Text != "" {
						if simplified && (ap.turnThoughts > 0 || len(ap.turnToolItems) > 0) {
							if summary := formatSimplifiedTurnSummary(ap.turnThoughts, ap.turnToolItems); summary != "" {
								ap.appendTranscript(fmt.Sprintf("\n  %sWorked >%s\n    %s└─ %s%s\n", ap.theme.Dim, reset, ap.theme.Dim, summary, reset))
							}
							ap.turnThoughts = 0
							ap.turnToolItems = nil
						}
						w, _ := ap.sv.Screen.Size()
						ap.appendModelText(ap.ui.MarkdownWidthThemed(p.Text, ap.modelMarkdownWidth(w), ap.theme))
					}
					continue
				}
				if simplified {
					if tc.Name != "set_session_name" && tc.Name != "finish_response" && tc.Name != "enter_edit_mode" {
						ap.appendToolGroupItem(tc.Name, tc.Arguments, toolResults[tc.ID])
					}
					continue
				}
				if ap.opts.Verbose {
					ap.appendTranscript(ap.ui.ToolCall(tc.Name, tc.Arguments, true))
				}
				if !ap.appendToolBlock(tc.Name, tc.Arguments, toolResults[tc.ID]) {
					w, _ := ap.sv.Screen.Size()
					ap.appendTranscript(components.FormatToolResultView(tc.Name, tc.Arguments, toolResults[tc.ID], ap.opts.Verbose, ap.expanded, ap.theme, w))
				}
			}
			if m.Content != "" {
				if simplified && len(m.ToolCalls) == 0 && (ap.turnThoughts > 0 || len(ap.turnToolItems) > 0) {
					if summary := formatSimplifiedTurnSummary(ap.turnThoughts, ap.turnToolItems); summary != "" {
						ap.appendTranscript(fmt.Sprintf("\n  %sWorked >%s\n    %s└─ %s%s\n", ap.theme.Dim, reset, ap.theme.Dim, summary, reset))
					}
					ap.turnThoughts = 0
					ap.turnToolItems = nil
				}
				w, _ := ap.sv.Screen.Size()
				ap.appendModelText(ap.ui.MarkdownWidthThemed(m.Content, ap.modelMarkdownWidth(w), ap.theme))
			}
		}
	}
	if len(sess.Messages) > 1 {
		ap.appendTurnFooter()
	}
}

func (ap *app) applySettings() {
	if v, ok := ap.settingsVals["tools.verbosity"].(string); ok && v != "" {
		ap.opts.Verbose = strings.EqualFold(v, "Verbose")
	} else if v, ok := ap.settingsVals["tools.verbose"].(bool); ok {
		ap.opts.Verbose = v
	}
	if name, ok := ap.settingsVals["appearance.theme"].(string); ok && name != "" {
		ap.theme = components.ThemeByName(name)
		ap.themeGen++
		components.SetOverlayTheme(ap.theme)
	}
	if v, present := ap.settingsVals["appearance.term_bg"]; present {
		// Empty clears the pane background; a valid #rrggbb overrides
		// any theme term_bg; invalid values leave the theme's as-is.
		if s, ok := v.(string); ok {
			ap.theme = ap.theme.WithTermBgHex(s)
		}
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
	if ap.theme.IsBlocky("command") {
		blockInner := components.BlockInnerWidth(width)
		var blockLines []string
		if ap.cmdLiveCmd != "" {
			for _, cl := range components.WrapRunes("$ "+ap.cmdLiveCmd, blockInner) {
				blockLines = append(blockLines, ap.theme.Bold+cl+reset)
			}
		} else {
			blockLines = append(blockLines, ap.theme.Dim+"live output"+reset)
		}
		blockLines = append(blockLines, "")
		if omitted > 0 {
			blockLines = append(blockLines, fmt.Sprintf("%s… (%d earlier lines)%s", ap.theme.Dim, omitted, reset))
		}
		for _, line := range lines {
			clamped := components.ClampANSI(line, blockInner)
			if strings.Contains(clamped, "\033[") {
				clamped += reset
			}
			blockLines = append(blockLines, clamped)
		}
		return "\n" + components.RenderBlockyBlock(ap.theme, width, ap.theme.Accent, "command", blockLines)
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

func (ap *app) liveTurnTokens() int {
	if ap.liveTurnChars == 0 && ap.liveTurnMsgs == 0 && ap.liveTurnImgs == 0 {
		return 0
	}
	return ap.liveTurnChars/4 + ap.liveTurnMsgs*4 + ap.liveTurnImgs*1000
}

func (ap *app) resolveActiveContextLimit() int {
	model := ap.activeModelName()
	if ap.modelRegistry != nil && model != "" {
		if entry, ok := ap.modelRegistry[model]; ok && entry.ContextTokens > 0 {
			return entry.ContextTokens
		}
	}
	cfg, _ := config.LoadContextConfig()
	provName := ""
	if ap.opts.Agent != nil {
		provName = ap.opts.Agent.ProviderName()
	}
	limit, _ := cfg.Resolve(provName, model)
	return limit
}

// contextUsage returns (used, limit, ratio) for the status line:
// used combines the active transcript baseline with live in-flight turn
// tokens so the counter updates continuously during streaming and tool calls.
func (ap *app) contextUsage() (int, int, float64) {
	live := ap.liveTurnTokens()
	if ap.remote != nil {
		if ap.remoteSession != nil && ap.remoteSession.ID == ap.sessionID {
			sess := ap.remoteSession
			var compKey int64
			if sess.Compaction != nil {
				compKey = sess.Compaction.CreatedAt.UnixNano()
			}
			limit := 0
			if ap.remoteUsage != nil {
				limit = ap.remoteUsage.Limit
			}
			key := fmt.Sprintf("remote|%s|%s|%d|%d|%d", ap.sessionID, ap.activeModelName(), len(sess.Messages), compKey, limit)
			if key != ap.usageKey {
				ap.usageKey = key
				ap.usageUsed = agent.EstimateTokens(sess.ActiveMessages())
				if limit == 0 {
					ap.usageLimit = ap.resolveActiveContextLimit()
				} else {
					ap.usageLimit = limit
				}
			}
		} else {
			key := "remote-init|" + ap.activeModelName()
			if ap.usageLimit == 0 || (strings.HasPrefix(ap.usageKey, "remote-init|") && ap.usageKey != key) {
				ap.usageKey = key
				ap.usageLimit = ap.resolveActiveContextLimit()
			}
		}
		used := ap.usageUsed + live
		ratio := 0.0
		if ap.usageLimit > 0 {
			ratio = float64(used) / float64(ap.usageLimit)
		}
		ap.usageRatio = ratio
		return used, ap.usageLimit, ratio
	}
	a := ap.opts.Agent
	sess := a.GetOrCreateSession(ap.sessionID)
	var compKey int64
	if sess.Compaction != nil {
		compKey = sess.Compaction.CreatedAt.UnixNano()
	}
	key := fmt.Sprintf("%s|%s|%d|%d", ap.sessionID, a.Model(), len(sess.Messages), compKey)
	if key != ap.usageKey {
		ap.usageKey = key
		ap.usageUsed, ap.usageLimit, _ = a.ContextUsage(sess)
	}
	// In local mode, sess.Messages only grows as messages are appended;
	// during an active run, include in-flight streamed tokens on top.
	used := ap.usageUsed
	if ap.running {
		used += live
	}
	ratio := 0.0
	if ap.usageLimit > 0 {
		ratio = float64(used) / float64(ap.usageLimit)
	}
	ap.usageRatio = ratio
	return used, ap.usageLimit, ratio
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
// right-aligned.
func statusLine(theme components.Theme, w, used, limit int, ratio float64) string {
	return statusLineWithModel(theme, w, "", "", used, limit, ratio)
}

// statusLineWithModel renders the under-chatbox status row with an
// adaptive, theme-matched model name on the left and context usage
// right-aligned. The model name hides or shortens based on TERM and
// terminal width so it never collides with token usage.
func statusLineWithModel(theme components.Theme, w int, model, termType string, used, limit int, ratio float64) string {
	right := fmt.Sprintf("%s · %s/%s tokens", formatPercent(ratio), formatTokenCount(used), formatTokenCount(limit))
	rightLen := len([]rune(right))
	leftBudget := w - rightLen - 2
	leftPlain := components.FormatModelName(model, components.LayoutForWidth(w), termType, components.ModelDisplayAuto, leftBudget)
	if leftPlain == "" {
		pad := w - rightLen
		if pad < 0 {
			pad = 0
		}
		return strings.Repeat(" ", pad) + theme.Accent + right + reset
	}
	left := theme.Dim + leftPlain + reset
	pad := w - len([]rune(leftPlain)) - rightLen
	if pad < 1 {
		pad = 1
	}
	return left + strings.Repeat(" ", pad) + theme.Accent + right + reset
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

func shimmerText(t components.Theme, text string, tick int) string {
	rs := []rune(text)
	if len(rs) == 0 {
		return ""
	}
	pos := tick % (len(rs) + 6)
	var sb strings.Builder
	for i, r := range rs {
		d := i - pos
		if d < 0 {
			d = -d
		}
		switch {
		case d == 0:
			sb.WriteString(t.Bold)
			sb.WriteRune(r)
			sb.WriteString(reset)
		case d == 1:
			sb.WriteString(t.Accent)
			sb.WriteRune(r)
			sb.WriteString(reset)
		default:
			sb.WriteString(t.Dim)
			sb.WriteRune(r)
			sb.WriteString(reset)
		}
	}
	return sb.String()
}

func (ap *app) toolVerbosity() string {
	if ap.opts.Verbose {
		return "verbose"
	}
	if v, ok := ap.settingsVals["tools.verbosity"].(string); ok && v != "" {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "verbose":
			return "verbose"
		case "simplified":
			return "simplified"
		default:
			return "exact"
		}
	}
	return "exact"
}

func (ap *app) appendTurnFooter() {
	used, limit, ratio := ap.contextUsage()
	var segs []string
	if limit > 0 {
		segs = append(segs, fmt.Sprintf("Context Used: %s/%s (%.0f%%)", formatTokenCount(used), formatTokenCount(limit), ratio*100))
	} else if used > 0 {
		segs = append(segs, fmt.Sprintf("Context Used: %s", formatTokenCount(used)))
	}
	if m := ap.activeModelName(); m != "" {
		segs = append(segs, m)
	}
	if ap.sessionID != "" {
		segs = append(segs, ap.sessionID)
	}
	if len(segs) == 0 {
		return
	}
	ap.appendTranscript(fmt.Sprintf("  %s%s%s\n\n", ap.theme.Dim, strings.Join(segs, " · "), reset))
}

func (ap *app) renderStreamMarkdown(streamText string, cw int, blockyModel bool) string {
	mw := ap.modelMarkdownWidth(cw)
	// For large streaming responses, split at a safe paragraph boundary
	// outside fenced code blocks so glamour only re-renders the active tail.
	if len(streamText) > 2048 {
		if splitIdx := safeMarkdownSplit(streamText); splitIdx > 0 {
			prefix := streamText[:splitIdx]
			tail := streamText[splitIdx+2:]
			pKey := fmt.Sprintf("%#v|%d|%s", ap.theme, mw, prefix)
			if ap.streamPrefixKey != pKey {
				ap.streamPrefixRaw = prefix
				ap.streamPrefixVal = ap.ui.MarkdownWidthThemed(prefix, mw, ap.theme)
				ap.streamPrefixKey = pKey
			}
			tailRendered := ""
			if strings.TrimSpace(tail) != "" {
				tailRendered = ap.ui.MarkdownWidthThemed(tail, mw, ap.theme)
			}
			combined := ap.streamPrefixVal
			if tailRendered != "" {
				if combined != "" {
					combined += "\n\n" + tailRendered
				} else {
					combined = tailRendered
				}
			}
			if blockyModel {
				return components.RenderBlockyBlock(ap.theme, cw, ap.theme.Border, "model", strings.Split(strings.TrimRight(combined, "\n"), "\n"))
			}
			return combined
		}
	}
	rendered := ap.ui.MarkdownWidthThemed(streamText, mw, ap.theme)
	if blockyModel {
		rendered = components.RenderBlockyBlock(ap.theme, cw, ap.theme.Border, "model", strings.Split(strings.TrimRight(rendered, "\n"), "\n"))
	}
	return rendered
}

func safeMarkdownSplit(s string) int {
	// Keep at most ~1500 bytes in the active tail when possible.
	searchEnd := len(s) - 1024
	if searchEnd <= 0 {
		return -1
	}
	inFence := false
	lastSafe := -1
	pos := 0
	for _, line := range strings.Split(s[:searchEnd], "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		}
		lineEnd := pos + len(line)
		if !inFence && lineEnd+1 < len(s) && s[lineEnd] == '\n' && s[lineEnd+1] == '\n' {
			lastSafe = lineEnd
		}
		pos = lineEnd + 1
	}
	return lastSafe
}

func (ap *app) formatPlanCreated(ps *agent.PlanState) string {
	if ps == nil || len(ps.Steps) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("\n  %sPlanned%s\n", ap.theme.Bold, reset))
	for _, s := range ps.Steps {
		switch s.Status {
		case agent.PlanStepDone:
			sb.WriteString(fmt.Sprintf("    %s✓ \033[9m%s\033[29m%s\n", ap.theme.Dim, s.Title, reset))
		case agent.PlanStepRunning:
			sb.WriteString(fmt.Sprintf("    %s %s%s%s\n", ap.theme.Gradient(brailleFrames[0]), ap.theme.Bold, s.Title, reset))
		default:
			sb.WriteString(fmt.Sprintf("    %s○ %s%s\n", ap.theme.Dim, s.Title, reset))
		}
	}
	sb.WriteByte('\n')
	return sb.String()
}

func (ap *app) formatPlanStepDone(ps *agent.PlanState, stepIDStr string) string {
	if ps == nil || len(ps.Steps) == 0 {
		return ""
	}
	var doneStep *agent.PlanStep
	for i := range ps.Steps {
		if fmt.Sprintf("%d", ps.Steps[i].ID) == stepIDStr {
			doneStep = &ps.Steps[i]
			break
		}
	}
	var sb strings.Builder
	sb.WriteByte('\n')
	if doneStep != nil {
		sb.WriteString(fmt.Sprintf("  %s✓ \033[9m%s\033[29m%s\n", ap.theme.Dim, doneStep.Title, reset))
		if doneStep.Info != "" {
			sb.WriteString(fmt.Sprintf("    %s%s%s\n", ap.theme.Dim, doneStep.Info, reset))
		}
	}
	if rs := ps.RunningStep(); rs != nil {
		sb.WriteString(fmt.Sprintf("  %s %s%s%s\n", ap.theme.Gradient(brailleFrames[ap.spinFrame%len(brailleFrames)]), ap.theme.Bold, rs.Title, reset))
	}
	sb.WriteByte('\n')
	return sb.String()
}

func planMenuSteps(ps *agent.PlanState) []components.PlanMenuStep {
	if ps == nil {
		return nil
	}
	out := make([]components.PlanMenuStep, 0, len(ps.Steps))
	for _, s := range ps.Steps {
		out = append(out, components.PlanMenuStep{
			ID:     s.ID,
			Title:  s.Title,
			Status: string(s.Status),
			Info:   s.Info,
		})
	}
	return out
}

func (ap *app) syncPlanQuickMenu() {
	pm, ok := ap.activeQuick.(*components.PlanQuickMenu)
	if !ok || ap.activePlan == nil {
		return
	}
	pm.Steps = planMenuSteps(ap.activePlan)
	ap.lastDrawKey = ""
}

func (ap *app) fetchSchedulesAndTasks() ([]components.PlanScheduleItem, []components.PlanTaskItem) {
	var scheds []agent.ScheduleInfo
	var tasks []target.TaskInfo
	if ap.remote != nil {
		ctx, cancel := context.WithTimeout(ap.ctx, 2*time.Second)
		if s, err := ap.remote.getSchedules(ctx, ap.sessionID); err == nil {
			scheds = s
		}
		if t, err := ap.remote.getTasks(ctx); err == nil {
			tasks = t
		}
		cancel()
	} else if ap.opts.Agent != nil {
		if sess := ap.opts.Agent.GetOrCreateSession(ap.sessionID); sess != nil {
			scheds = sess.Schedules().List()
		}
		for _, tgt := range ap.opts.Agent.Registry().Targets() {
			if lt, ok := tgt.(*target.LocalTarget); ok && lt.Tasks() != nil {
				tasks = append(tasks, lt.Tasks().List()...)
			}
		}
	}
	sItems := make([]components.PlanScheduleItem, 0, len(scheds))
	for _, sc := range scheds {
		sItems = append(sItems, components.PlanScheduleItem{
			ID:             sc.ID,
			Kind:           sc.Kind,
			Prompt:         sc.Prompt,
			Status:         sc.Status,
			TimerCondition: sc.TimerCondition,
			NextFireAt:     sc.NextFireAt,
		})
	}
	tItems := make([]components.PlanTaskItem, 0, len(tasks))
	for _, tk := range tasks {
		elapsed := int(tk.ElapsedMs / 1000)
		if tk.RunningForSec > 0 {
			elapsed = int(tk.RunningForSec)
		}
		if elapsed < 0 {
			elapsed = 0
		}
		tItems = append(tItems, components.PlanTaskItem{
			ID:         tk.TaskID,
			Command:    tk.Command,
			Status:     tk.Status,
			ElapsedSec: elapsed,
			Output:     tk.OutputTail,
		})
	}
	return sItems, tItems
}

func (ap *app) refreshPlanQuickMenuData() {
	pm, ok := ap.activeQuick.(*components.PlanQuickMenu)
	if !ok {
		return
	}
	sItems, tItems := ap.fetchSchedulesAndTasks()
	pm.Schedules = sItems
	pm.Tasks = tItems
	ap.lastDrawKey = ""
}

func (ap *app) openPlanQuickMenu() {
	ps := ap.activePlan
	if ap.remote != nil {
		ctx, cancel := context.WithTimeout(ap.ctx, 2*time.Second)
		if fetched, err := ap.remote.getPlan(ctx, ap.sessionID); err == nil && fetched != nil && len(fetched.Steps) > 0 {
			ps = fetched
			ap.activePlan = fetched
		}
		cancel()
	} else if ap.opts.Agent != nil {
		if sess := ap.opts.Agent.GetOrCreateSession(ap.sessionID); sess != nil && sess.Plan != nil {
			ps = sess.Plan
			ap.activePlan = sess.Plan
		}
	}
	sItems, tItems := ap.fetchSchedulesAndTasks()
	ap.activeQuick = &components.PlanQuickMenu{
		Pos:       components.QuickMenuBelow,
		Steps:     planMenuSteps(ps),
		Schedules: sItems,
		Tasks:     tItems,
		SpinFrame: ap.spinFrame,
		OnSelect: func(kind, id string) {
			ap.activeQuick = nil
			if kind == "task" {
				ap.openTaskOutputPopup(id)
			} else if kind == "schedule" {
				ap.openSchedulePopup(id)
			}
			ap.lastDrawKey = ""
		},
		OnClose: func() {
			ap.activeQuick = nil
			ap.lastDrawKey = ""
		},
	}
	ap.lastDrawKey = ""
}

func (ap *app) lookupTaskInfo(id string) (target.TaskInfo, bool) {
	if ap.remote != nil {
		ctx, cancel := context.WithTimeout(ap.ctx, 2*time.Second)
		defer cancel()
		tk, err := ap.remote.getTask(ctx, id)
		return tk, err == nil
	}
	if ap.opts.Agent != nil {
		for _, tgt := range ap.opts.Agent.Registry().Targets() {
			if lt, ok := tgt.(*target.LocalTarget); ok && lt.Tasks() != nil {
				if tk, err := lt.Tasks().Status(id, 30); err == nil {
					return tk, true
				}
			}
		}
	}
	return target.TaskInfo{}, false
}

func (ap *app) openTaskOutputPopup(id string) {
	ap.activePopupTaskID = id
	ap.refreshTaskOutputPopup()
}

func (ap *app) refreshTaskOutputPopup() {
	tk, ok := ap.lookupTaskInfo(ap.activePopupTaskID)
	if !ok {
		return
	}
	elapsed := int(tk.ElapsedMs / 1000)
	if tk.RunningForSec > 0 {
		elapsed = int(tk.RunningForSec)
	}
	body := []string{
		fmt.Sprintf("%sCommand:%s %s", ap.theme.Bold, reset, tk.Command),
		fmt.Sprintf("%sStatus:%s %s (%ds)", ap.theme.Bold, reset, tk.Status, elapsed),
		"",
	}
	outLines := strings.Split(strings.TrimRight(tk.OutputTail, "\n"), "\n")
	if len(outLines) == 1 && outLines[0] == "" {
		body = append(body, ap.theme.Dim+"(no output yet)"+reset)
	} else {
		if len(outLines) > 18 {
			outLines = outLines[len(outLines)-18:]
		}
		body = append(body, outLines...)
	}
	var btns []components.PopupButton
	if tk.Status == "running" {
		btns = append(btns, components.PopupButton{Label: "Kill", Action: "kill"})
	}
	btns = append(btns, components.PopupButton{Label: "Close", Action: "close", Primary: true})
	taskID := tk.TaskID
	ap.activePopup = &components.PopupBubble{
		Title:             "Terminal Task: " + taskID,
		Body:              body,
		Buttons:           btns,
		Align:             components.AlignRight,
		MaxWidth:          84,
		DismissOnBackdrop: true,
		OnAction: func(action string) {
			ap.activePopupTaskID = ""
			if action == "kill" {
				if ap.remote != nil {
					ctx, cancel := context.WithTimeout(ap.ctx, 2*time.Second)
					_ = ap.remote.killTask(ctx, taskID)
					cancel()
				} else if ap.opts.Agent != nil {
					for _, tgt := range ap.opts.Agent.Registry().Targets() {
						if lt, ok := tgt.(*target.LocalTarget); ok && lt.Tasks() != nil {
							_, _ = lt.Tasks().Kill(taskID)
						}
					}
				}
			}
		},
	}
	ap.lastDrawKey = ""
}

func (ap *app) openSchedulePopup(id string) {
	sItems, _ := ap.fetchSchedulesAndTasks()
	for _, sc := range sItems {
		if sc.ID != id {
			continue
		}
		rem := sc.Status
		if sc.Status == "active" && !sc.NextFireAt.IsZero() {
			d := int(time.Until(sc.NextFireAt).Seconds())
			if d < 0 {
				d = 0
			}
			rem = fmt.Sprintf("active · %ds remaining", d)
		}
		body := []string{
			fmt.Sprintf("%sKind:%s %s", ap.theme.Bold, reset, sc.Kind),
			fmt.Sprintf("%sStatus:%s %s", ap.theme.Bold, reset, rem),
			fmt.Sprintf("%sCondition:%s %s", ap.theme.Bold, reset, sc.TimerCondition),
			"",
			fmt.Sprintf("%sPrompt:%s %s", ap.theme.Bold, reset, sc.Prompt),
		}
		var btns []components.PopupButton
		if sc.Status == "active" {
			btns = append(btns, components.PopupButton{Label: "Cancel Schedule", Action: "cancel"})
		}
		btns = append(btns, components.PopupButton{Label: "Close", Action: "close", Primary: true})
		schedID := sc.ID
		ap.activePopup = &components.PopupBubble{
			Title:             "Schedule: " + schedID,
			Body:              body,
			Buttons:           btns,
			Align:             components.AlignRight,
			MaxWidth:          76,
			DismissOnBackdrop: true,
			OnAction: func(action string) {
				if action == "cancel" {
					if ap.remote != nil {
						ctx, cancel := context.WithTimeout(ap.ctx, 2*time.Second)
						_ = ap.remote.cancelSchedule(ctx, ap.sessionID, schedID)
						cancel()
					} else if ap.opts.Agent != nil {
						if sess := ap.opts.Agent.GetOrCreateSession(ap.sessionID); sess != nil {
							sess.Schedules().Cancel(schedID)
						}
					}
				}
			},
		}
		ap.lastDrawKey = ""
		return
	}
}

func (ap *app) formatWakeNotification(note string) string {
	if !strings.Contains(note, `<system type="schedule"`) {
		return ""
	}
	// Extract the body between > and </system>.
	body := note
	if i := strings.Index(body, ">"); i >= 0 {
		body = body[i+1:]
	}
	if j := strings.LastIndex(body, "</system>"); j >= 0 {
		body = body[:j]
	}
	body = strings.Join(strings.Fields(strings.TrimSpace(body)), " ")
	if len([]rune(body)) > 96 {
		body = string([]rune(body)[:95]) + "…"
	}
	label := "Schedule fired"
	if strings.Contains(note, `kind="timer"`) {
		label = "Timer fired"
	} else if strings.Contains(note, `kind="interval"`) {
		label = "Interval tick"
	} else if strings.Contains(note, `kind="cron"`) {
		label = "Cron tick"
	}
	if body != "" {
		return fmt.Sprintf("\n  %s· %s:%s %s%s%s\n", ap.theme.Accent, label, reset, ap.theme.Dim, body, reset)
	}
	return fmt.Sprintf("\n  %s· %s%s\n", ap.theme.Accent, label, reset)
}

func (ap *app) formatUserBlock(text string) string {
	ap.lastModelText = ""
	ap.turnThoughts = 0
	ap.turnToolItems = nil
	ap.workingItemExpanded = nil
	ap.phaseSpinBase = ap.spinTick
	if ap.theme.IsBlocky("user") {
		w := ap.lastW
		if w <= 0 {
			w = 80
		}
		wrapped := wrapPlainLines(text, components.BlockInnerWidth(w))
		styled := make([]string, len(wrapped))
		for i, line := range wrapped {
			styled[i] = ap.theme.UserTextANSI() + line + reset
		}
		return "\n" + components.RenderBlockyBlock(ap.theme, w, ap.theme.Accent, "user", styled) + "\n"
	}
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
