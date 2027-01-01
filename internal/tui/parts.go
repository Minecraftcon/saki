package tui

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	"saki/internal/target"
	"saki/internal/tui/components"
)

// Structured transcript model.
//
// The transcript is a list of parts in arrival order, mirroring the
// daemon's session messages. The TUI is a pure subscriber/renderer:
// it never builds the transcript by string surgery at draw time.
// Each part renders (at the current width/theme/expand state) into a
// cached string; assembleParts concatenates the cached renders.
// Appending a part or toggling one bumps partsGen, which is the
// only invalidation signal draw() needs — no whole-transcript
// hashing, splitting or re-rendering per frame. Raw parts (status
// lines, markdown already rendered on-mode) coalesce into runs.
//
// Part kinds: raw text runs, reasoning blocks, tool blocks
// (run_command / multi_replace_in_file — tap-to-expand/collapse),
// and background-task status blocks. Tap hit-testing uses the
// logical-line spans recorded during assembly.

type partKind int

const (
	partRaw partKind = iota
	partReasoning
	partTool
	partToolGroup
	partBackground
)

type toolGroupItem struct {
	name    string
	args    json.RawMessage
	result  string
	verbose bool
}

type part struct {
	kind partKind
	id   string // collapsible/background parts: unique within session view

	raw string // partRaw: pre-rendered ANSI runs (coalesced)

	// reasoning payload
	text      string
	secs      int
	live      bool      // reasoning still streaming (renders uncached, "Thinking" label)
	liveStart time.Time // when the live reasoning part was created

	// tool payload
	name    string
	args    json.RawMessage
	result  string
	verbose bool
	group   []toolGroupItem

	overrideKey string // collapsible parts: content-hash expand override key
	taskID      string // partBackground

	cacheKey string
	cacheVal string
}

// collapsibleSpan is a part's [start,end) logical-line range in the
// most recently drawn (assembled) transcript, header lines included.
type collapsibleSpan struct {
	id         string
	start, end int
}

const (
	fnvOffset64 = 1469598103934665603
	fnvPrime64  = 1099511628211
)

func (ap *app) hashWrite(s string) {
	if ap.partsHash == 0 {
		ap.partsHash = fnvOffset64
	}
	h := ap.partsHash
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= fnvPrime64
	}
	ap.partsHash = h
}

// appendRaw appends pre-rendered transcript text, coalescing with
// the previous part when it is also raw.
func (ap *app) appendRaw(s string) {
	if s == "" {
		return
	}
	ap.hashWrite(s)
	if n := len(ap.parts); n > 0 && ap.parts[n-1].kind == partRaw {
		ap.parts[n-1].raw += s
	} else {
		ap.parts = append(ap.parts, &part{kind: partRaw, raw: s})
	}
	ap.partsGen++
	ap.partsApproxLen += len(s)
	ap.trimPartsIfNeeded()
}

func (ap *app) trimPartsIfNeeded() {
	const maxPartsBytes = 8 * 1024 * 1024
	const keepBytes = 4 * 1024 * 1024
	const minKeepParts = 100
	if ap.partsApproxLen <= maxPartsBytes || len(ap.parts) <= minKeepParts {
		return
	}
	cut := 0
	for cut < len(ap.parts)-minKeepParts && ap.partsApproxLen > keepBytes {
		p := ap.parts[cut]
		sz := len(p.raw) + len(p.text) + len(p.result) + len(p.cacheVal)
		ap.partsApproxLen -= sz
		cut++
	}
	if cut > 0 {
		ap.parts = append([]*part(nil), ap.parts[cut:]...)
	}
}

func (ap *app) appendPart(p *part) {
	ap.hashWrite(p.id + p.overrideKey + p.taskID)
	ap.parts = append(ap.parts, p)
	if p.id != "" {
		if ap.partByID == nil {
			ap.partByID = map[string]*part{}
		}
		ap.partByID[p.id] = p
	}
	ap.partsGen++
	ap.partsApproxLen += len(p.text) + len(p.result) + len(p.raw) + 64
}

// resetParts clears the transcript (session switch/resume/recompose).
// Per-content expand overrides intentionally survive.
func (ap *app) resetParts() {
	ap.parts = nil
	ap.partByID = nil
	ap.partsGen++
	ap.partsHash = fnvOffset64
	ap.partsApproxLen = 0
	ap.assembleKey = ""
	ap.assembleVal = ""
	ap.assembleSpans = nil
	ap.blockSpans = nil
	ap.tapMarker = ""
}

// partsStringText assembles the transcript text at width (used by
// tests and diagnostics; draw() uses assembleParts directly).
func (ap *app) partsString(width int) string {
	s, _ := ap.assembleParts(width)
	return s
}

// assembleParts renders and concatenates all parts at width,
// returning the text and the collapsible parts' logical-line spans
// relative to the parts text (draw() offsets them by the banner
// header). The assembled string is cached on (partsGen, width,
// expanded, themeGen); per-part renders are cached separately.
func (ap *app) assembleParts(width int) (string, []collapsibleSpan) {
	key := fmt.Sprintf("%d|%d|%t|%d", ap.partsGen, width, ap.expanded, ap.themeGen)
	if key == ap.assembleKey {
		return ap.assembleVal, ap.assembleSpans
	}
	var sb strings.Builder
	if ap.partsApproxLen > 0 {
		sb.Grow(ap.partsApproxLen)
	}
	var spans []collapsibleSpan
	curLine := 0
	for _, p := range ap.parts {
		s := ap.renderPart(p, width)
		start := curLine
		n := strings.Count(s, "\n")
		end := start + n
		if s != "" && !strings.HasSuffix(s, "\n") {
			end++
		}
		if p.kind == partReasoning || p.kind == partTool || p.kind == partToolGroup {
			spans = append(spans, collapsibleSpan{id: p.id, start: start, end: end})
		}
		curLine = start + n
		sb.WriteString(s)
	}
	val := sb.String()
	ap.assembleKey = key
	ap.assembleVal = val
	ap.assembleSpans = spans
	return val, spans
}

// renderPart renders one part at width, using its cache when the
// (width, expand state, theme generation) key is unchanged.
func (ap *app) renderPart(p *part, width int) string {
	switch p.kind {
	case partRaw:
		return p.raw
	case partBackground:
		return ap.renderBackgroundPart(p, width)
	}
	eff := ap.effectiveExpanded(p)
	if p.kind == partReasoning && p.live {
		// Live reasoning grows per delta: render fresh (uncached).
		secs := int(time.Since(p.liveStart).Seconds())
		return ap.formatReasoningBlock(p.text, secs, eff, width, true)
	}
	key := fmt.Sprintf("%d|%t|%d", width, eff, ap.themeGen)
	if key == p.cacheKey {
		return p.cacheVal
	}
	var rendered string
	switch p.kind {
	case partReasoning:
		rendered = ap.formatReasoningBlock(p.text, p.secs, eff, width, false)
	case partToolGroup:
		rendered = ap.formatToolGroupBlock(p.group, eff, width)
	default:
		rendered = components.FormatToolResultView(p.name, p.args, p.result, p.verbose, eff, ap.theme, width)
	}
	p.cacheKey = key
	p.cacheVal = rendered
	return rendered
}

// effectiveExpanded reports a part's expand state: its tap override
// if set, else the global Ctrl+O default.
func (ap *app) effectiveExpanded(p *part) bool {
	if ov, ok := ap.blockOverrides[p.overrideKey]; ok {
		return ov
	}
	return ap.expanded
}

// --- tail helpers (appendModelText spacing) ---

func (ap *app) lastPart() *part {
	if len(ap.parts) == 0 {
		return nil
	}
	return ap.parts[len(ap.parts)-1]
}

// partsEndBlankLine reports whether the assembled transcript ends
// with a blank line (i.e. "\n\n").
func (ap *app) partsEndBlankLine() bool {
	p := ap.lastPart()
	if p == nil {
		return false
	}
	if p.kind == partRaw {
		return strings.HasSuffix(p.raw, "\n\n")
	}
	if p.cacheVal != "" {
		return strings.HasSuffix(p.cacheVal, "\n\n")
	}
	// Unrendered collapsible parts: reasoning expanded ends with a
	// blank line; everything else ends with a single newline.
	return p.kind == partReasoning && ap.effectiveExpanded(p)
}

// partsEndNewline reports whether the transcript ends with "\n".
func (ap *app) partsEndNewline() bool {
	p := ap.lastPart()
	if p == nil {
		return false
	}
	if p.kind == partRaw {
		return strings.HasSuffix(p.raw, "\n")
	}
	return true // all structured renders end with "\n"
}

// --- collapsible part creation ---

func isCollapsibleTool(name string) bool {
	return name == "run_command" || name == "multi_replace_in_file"
}

func overrideKeyFor(kind, payload string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(kind))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(payload))
	return fmt.Sprintf("%x", h.Sum64())
}

func (ap *app) nextPartID(prefix string) string {
	ap.blockSeq++
	return fmt.Sprintf("%s%d", prefix, ap.blockSeq)
}

// appendReasoningBlock adds a finished thought block as a part,
// skipping empty or consecutive duplicate reasoning blocks.
func (ap *app) appendReasoningBlock(text string, secs int) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if n := len(ap.parts); n > 0 && ap.parts[n-1].kind == partReasoning && ap.parts[n-1].text == text {
		return
	}
	key := overrideKeyFor("reasoning", text)
	ap.appendPart(&part{
		kind:        partReasoning,
		id:          ap.nextPartID("r"),
		overrideKey: key,
		text:        text,
		secs:        secs,
	})
}

// startLiveReasoning creates the reasoning part on the first
// reasoning_delta, so the thinking block is a real (tappable) part
// while it streams instead of draw-time-only text. The override key
// is provisional (from the first delta) and migrated to the final
// content hash on finalize.
func (ap *app) startLiveReasoning(initial string) *part {
	p := &part{
		kind:        partReasoning,
		id:          ap.nextPartID("r"),
		overrideKey: overrideKeyFor("reasoning", initial),
		text:        initial,
		live:        true,
		liveStart:   time.Now(),
	}
	ap.liveReasoning = p
	ap.appendPart(p)
	return p
}

// appendLiveReasoningDelta grows the live reasoning part.
func (ap *app) appendLiveReasoningDelta(content string) {
	p := ap.liveReasoning
	if p == nil {
		return
	}
	p.text += content
	ap.hashWrite(content)
	ap.partsGen++
	ap.partsApproxLen += len(content)
}

// finalizeLiveReasoning turns the live part into a completed one
// (authoritative final text when non-empty), migrating any tap
// override taken under the provisional key.
func (ap *app) finalizeLiveReasoning(finalText string) {
	p := ap.liveReasoning
	if p == nil {
		return
	}
	if finalText != "" {
		p.text = finalText
	}
	secs := int(time.Since(p.liveStart).Seconds())
	if secs < 1 {
		secs = 1
	}
	p.secs = secs
	p.live = false
	p.cacheKey = ""
	finalKey := overrideKeyFor("reasoning", p.text)
	if ap.blockOverrides != nil {
		if ov, ok := ap.blockOverrides[p.overrideKey]; ok && finalKey != p.overrideKey {
			ap.blockOverrides[finalKey] = ov
			delete(ap.blockOverrides, p.overrideKey)
		}
	}
	p.overrideKey = finalKey
	ap.liveReasoning = nil
	ap.partsGen++
}

func (ap *app) appendToolGroupItem(name string, args json.RawMessage, result string) bool {
	if name == "set_session_name" || name == "finish_response" || name == "enter_edit_mode" {
		return false
	}
	item := toolGroupItem{
		name:    name,
		args:    append([]byte(nil), args...),
		result:  result,
		verbose: ap.opts.Verbose,
	}
	if last := ap.lastPart(); last != nil && last.kind == partToolGroup {
		last.group = append(last.group, item)
		last.cacheKey = ""
		ap.hashWrite(name + result)
		ap.partsGen++
		ap.partsApproxLen += len(result) + 32
		ap.trimPartsIfNeeded()
		return true
	}
	key := ap.nextPartID("tgk")
	ap.appendPart(&part{
		kind:        partToolGroup,
		id:          ap.nextPartID("tg"),
		overrideKey: key,
		group:       []toolGroupItem{item},
	})
	return true
}

func formatSimplifiedTurnSummary(thoughts int, items []toolGroupItem) string {
	var reads, writes, edits, runs, others int
	for _, it := range items {
		switch it.name {
		case "read_file":
			reads++
		case "write_file":
			writes++
		case "multi_replace_in_file":
			edits++
		case "run_command":
			runs++
		default:
			others++
		}
	}
	var out []string
	add := func(n int, singular, plural string) {
		if n <= 0 {
			return
		}
		if n == 1 {
			out = append(out, fmt.Sprintf("1 %s", singular))
		} else {
			out = append(out, fmt.Sprintf("%d %s", n, plural))
		}
	}
	add(thoughts, "Thought", "Thoughts")
	add(reads, "Read", "Reads")
	add(writes, "Write", "Writes")
	add(edits, "Edit", "Edits")
	add(runs, "Command", "Commands")
	add(others, "Tool", "Tools")
	return strings.Join(out, ", ")
}

func formatToolGroupSummary(items []toolGroupItem) string {
	var reads, writes, runs, lists, greps, webs, others int
	for _, it := range items {
		switch it.name {
		case "read_file":
			reads++
		case "write_file", "multi_replace_in_file":
			writes++
		case "run_command":
			runs++
		case "list_dir":
			lists++
		case "grep_search":
			greps++
		case "web":
			webs++
		default:
			others++
		}
	}
	var parts []string
	add := func(n int, capVerb, lowVerb, singular, plural string) {
		if n <= 0 {
			return
		}
		v := capVerb
		if len(parts) > 0 {
			v = lowVerb
		}
		if n == 1 {
			parts = append(parts, fmt.Sprintf("%s 1 %s", v, singular))
		} else {
			parts = append(parts, fmt.Sprintf("%s %d %s", v, n, plural))
		}
	}
	add(reads, "Read", "read", "file", "files")
	add(writes, "Wrote", "wrote", "file", "files")
	add(runs, "Ran", "ran", "command", "commands")
	add(lists, "Listed", "listed", "dir", "dirs")
	add(greps, "Searched", "searched", "pattern", "patterns")
	add(webs, "Fetched", "fetched", "web query", "web queries")
	add(others, "Executed", "executed", "tool", "tools")
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	case 2:
		return parts[0] + " and " + parts[1]
	default:
		return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
	}
}

func (ap *app) formatToolGroupBlock(items []toolGroupItem, expanded bool, width int) string {
	summary := formatToolGroupSummary(items)
	if !expanded {
		return fmt.Sprintf("  %s·%s %s%s%s\n", ap.theme.Dim, reset, ap.theme.Dim, summary, reset)
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("  %s·%s %s%s%s\n", ap.theme.Accent, reset, ap.theme.Bold, summary, reset))
	for _, it := range items {
		sb.WriteString(components.FormatToolResultView(it.name, it.args, it.result, it.verbose, true, ap.theme, width))
	}
	return sb.String()
}

// appendToolBlock adds a tool result as a collapsible part when the
// tool has one (run_command, multi_replace_in_file). Reports false
// for one-liner tools, which render inline as raw text.
func (ap *app) appendToolBlock(name string, args json.RawMessage, result string) bool {
	if !isCollapsibleTool(name) {
		return false
	}
	payload := name + "\x00" + string(args) + "\x00" + result
	ap.appendPart(&part{
		kind:        partTool,
		id:          ap.nextPartID("t"),
		overrideKey: overrideKeyFor("tool", payload),
		name:        name,
		args:        append(json.RawMessage(nil), args...),
		result:      result,
		verbose:     ap.opts.Verbose,
	})
	return true
}

// appendBackgroundPart adds a background-task status block as a part.
func (ap *app) appendBackgroundPart(taskID string) {
	ap.appendPart(&part{
		kind:   partBackground,
		id:     ap.nextPartID("bg"),
		taskID: taskID,
	})
}

// backgroundTaskInfo looks up one background task (daemon cache in
// remote mode, local registry otherwise).
func (ap *app) backgroundTaskInfo(taskID string) (target.TaskInfo, bool) {
	if ap.remote != nil {
		ap.ensureRemoteTasksFetch()
		for _, info := range ap.remoteTasks {
			if info.TaskID == taskID {
				return info, true
			}
		}
		return target.TaskInfo{}, false
	}
	if ap.opts.Agent == nil {
		return target.TaskInfo{}, false
	}
	for _, tgt := range ap.opts.Agent.Registry().Targets() {
		if lt, ok := tgt.(*target.LocalTarget); ok && lt.Tasks() != nil {
			for _, info := range lt.Tasks().List() {
				if info.TaskID == taskID {
					return info, true
				}
			}
		}
	}
	return target.TaskInfo{}, false
}

func (ap *app) renderBackgroundPart(p *part, width int) string {
	info, ok := ap.backgroundTaskInfo(p.taskID)
	if !ok {
		p.cacheKey = ""
		p.cacheVal = ""
		return ""
	}
	innerW := width - 6
	if innerW < 24 {
		innerW = 24
	}
	th := fnv.New64a()
	_, _ = th.Write([]byte(info.OutputTail))
	key := fmt.Sprintf("%d|%t|%s|%d|%x", width, ap.expanded, info.Status, info.ElapsedMs/1000, th.Sum64())
	if key == p.cacheKey {
		return p.cacheVal
	}
	rendered := ap.formatSingleBackgroundTask(info, innerW)
	p.cacheKey = key
	p.cacheVal = rendered
	return rendered
}

// --- tap-to-toggle ---

// markerAtRow returns the collapsible part id covering screen row
// y in the most recent frame, or "".
func (ap *app) markerAtRow(y int) string {
	if ap.sv == nil {
		return ""
	}
	line := ap.sv.LogicalLineAtRow(y)
	if line < 0 {
		return ""
	}
	for _, sp := range ap.blockSpans {
		if line >= sp.start && line < sp.end {
			return sp.id
		}
	}
	return ""
}

// toggleBlock flips one part's expand override (against its
// effective state) and invalidates the assembled transcript.
func (ap *app) toggleBlock(id string) {
	if id == "working_live" {
		ap.expanded = !ap.expanded
		ap.lastDrawKey = ""
		ap.tapMarker = ""
		return
	}
	if strings.HasPrefix(id, "working_item_") {
		if idx, err := strconv.Atoi(strings.TrimPrefix(id, "working_item_")); err == nil {
			if ap.workingItemExpanded == nil {
				ap.workingItemExpanded = map[int]bool{}
			}
			ap.workingItemExpanded[idx] = !ap.workingItemExpanded[idx]
			ap.lastDrawKey = ""
		}
		ap.tapMarker = ""
		return
	}
	p := ap.partByID[id]
	if p == nil {
		return
	}
	if ap.blockOverrides == nil {
		ap.blockOverrides = map[string]bool{}
	}
	ap.blockOverrides[p.overrideKey] = !ap.effectiveExpanded(p)
	ap.blocksGen++
	ap.partsGen++
	ap.tapMarker = ""
}
