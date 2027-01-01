package components

import (
	"encoding/base64"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/atotto/clipboard"
	"github.com/gdamore/tcell/v2"
)

// StyledCell represents a single rune with its tcell style.
type StyledCell struct {
	R     rune
	Style tcell.Style
}

// ParseANSILine converts a line containing ANSI SGR sequences into styled cells.
func ParseANSILine(s string, base tcell.Style) []StyledCell {
	var cells []StyledCell
	style := base
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] == '\033' && i+1 < len(rs) && rs[i+1] == '[' {
			j := i + 2
			for j < len(rs) && !((rs[j] >= 'A' && rs[j] <= 'Z') || (rs[j] >= 'a' && rs[j] <= 'z')) {
				j++
			}
			if j < len(rs) && rs[j] == 'm' {
				style = applySGR(style, base, string(rs[i+2:j]))
			}
			i = j
			continue
		}
		if rs[i] == '\r' {
			continue
		}
		if rs[i] == '\t' {
			for k := 0; k < 4; k++ {
				cells = append(cells, StyledCell{R: ' ', Style: style})
			}
			continue
		}
		cells = append(cells, StyledCell{R: rs[i], Style: style})
	}
	return cells
}

func applySGR(style, base tcell.Style, params string) tcell.Style {
	if params == "" || params == "0" {
		return base
	}
	parts := strings.Split(params, ";")
	for i := 0; i < len(parts); i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			continue
		}
		switch {
		case n == 0:
			style = base
		case n == 1:
			style = style.Bold(true)
		case n == 2:
			style = style.Dim(true)
		case n == 3:
			style = style.Italic(true)
		case n == 4:
			style = style.Underline(true)
		case n == 7:
			style = style.Reverse(true)
		case n == 22:
			style = style.Bold(false).Dim(false)
		case n == 23:
			style = style.Italic(false)
		case n == 24:
			style = style.Underline(false)
		case n == 27:
			style = style.Reverse(false)
		case n >= 30 && n <= 37:
			style = style.Foreground(tcell.PaletteColor(n - 30))
		case n == 39:
			style = style.Foreground(tcell.ColorDefault)
		case n >= 40 && n <= 47:
			style = style.Background(tcell.PaletteColor(n - 40))
		case n == 49:
			style = style.Background(tcell.ColorDefault)
		case n >= 90 && n <= 97:
			style = style.Foreground(tcell.PaletteColor(n - 90 + 8))
		case n >= 100 && n <= 107:
			style = style.Background(tcell.PaletteColor(n - 100 + 8))
		case n == 38 && i+2 < len(parts) && parts[i+1] == "5":
			if c, err := strconv.Atoi(parts[i+2]); err == nil {
				style = style.Foreground(tcell.PaletteColor(c))
			}
			i += 2
		case n == 48 && i+2 < len(parts) && parts[i+1] == "5":
			if c, err := strconv.Atoi(parts[i+2]); err == nil {
				style = style.Background(tcell.PaletteColor(c))
			}
			i += 2
		case n == 38 && i+4 < len(parts) && parts[i+1] == "2":
			r, _ := strconv.Atoi(parts[i+2])
			g, _ := strconv.Atoi(parts[i+3])
			b, _ := strconv.Atoi(parts[i+4])
			style = style.Foreground(tcell.NewRGBColor(int32(r), int32(g), int32(b)))
			i += 4
		case n == 48 && i+4 < len(parts) && parts[i+1] == "2":
			r, _ := strconv.Atoi(parts[i+2])
			g, _ := strconv.Atoi(parts[i+3])
			b, _ := strconv.Atoi(parts[i+4])
			style = style.Background(tcell.NewRGBColor(int32(r), int32(g), int32(b)))
			i += 4
		}
	}
	return style
}

// WrapStyledLines splits raw ANSI text into wrapped rows of at most width cells.
func WrapStyledLines(text string, width int, base tcell.Style) [][]StyledCell {
	if width < 1 {
		width = 1
	}
	const maxWrapTextBytes = 128 * 1024
	if len(text) > maxWrapTextBytes {
		tail := text[len(text)-maxWrapTextBytes:]
		if nl := strings.IndexByte(tail, '\n'); nl >= 0 && nl+1 < len(tail) {
			text = tail[nl+1:]
		} else {
			text = tail
		}
	}
	var out [][]StyledCell
	for _, raw := range strings.Split(text, "\n") {
		out = append(out, wrapOneLine(ParseANSILine(raw, base), width)...)
	}
	return out
}

// wrapOneLine wraps a single logical line's cells to width-cell rows.
func wrapOneLine(cells []StyledCell, width int) [][]StyledCell {
	if len(cells) == 0 {
		return [][]StyledCell{nil}
	}
	var out [][]StyledCell
	for len(cells) > width {
		split := width
		// Prefer breaking at the last space within width to avoid splitting words.
		for k := width; k > width/2; k-- {
			if cells[k-1].R == ' ' {
				split = k
				break
			}
		}
		out = append(out, cells[:split])
		cells = cells[split:]
		for len(cells) > 0 && cells[0].R == ' ' {
			cells = cells[1:]
		}
		// A remainder of only padding spaces (e.g. the trailing pad
		// of a diff row that wrapped) is not a line: emitting it
		// puts a phantom blank row after every wrapped row.
		blank := true
		for _, c := range cells {
			if c.R != ' ' {
				blank = false
				break
			}
		}
		if blank {
			cells = nil
		}
	}
	if cells != nil {
		out = append(out, cells)
	}
	return out
}

// ScreenView wraps a tcell.Screen with scrollback, virtualized selection, and natural inline chat rendering.
type ScreenView struct {
	Screen       tcell.Screen
	ScrollOffset int // 0 = pinned to bottom, >0 = lines scrolled up
	BaseStyle    tcell.Style
	DeferShow    bool // when true, caller flushes Screen.Show() after overlays

	lastW       int
	lastH       int
	lastTRows   int
	lastPromptY int
	// Per-logical-line wrap cache for the transcript (keyed by raw
	// line; reset on width/base-style change). A frame re-wraps only
	// lines whose text changed — previously every frame re-parsed
	// and re-wrapped the entire scrollback.
	wrapCache      map[string][][]StyledCell
	wrapCacheKey   string
	lastWrapText   string
	lastWrapRows   [][]StyledCell
	lastWrapStarts []int
	// lastRowLine maps each screen row of the most recent Render to
	// the logical (unwrapped) transcript line index drawn there, or
	// -1 for prompt/extra/blank rows. Used for tap hit-testing.
	lastRowLine []int
	selecting   bool
	hasSel      bool
	selStartX   int
	selStartY   int
	selEndX     int
	selEndY     int
}

// HandleSelection processes Button1 mouse events for virtualized drag-to-select & copy.
// Returns true if the event was handled as selection.
func (sv *ScreenView) HandleSelection(e *tcell.EventMouse) bool {
	btns := e.Buttons()
	x, y := e.Position()
	if btns&tcell.Button1 != 0 {
		_, h := sv.Screen.Size()
		if !sv.selecting {
			sv.selecting = true
			sv.hasSel = true
			sv.selStartX, sv.selStartY = x, y
			sv.selEndX, sv.selEndY = x, y
		} else {
			sv.selEndX, sv.selEndY = x, y
			if y <= 0 {
				sv.ScrollUp(1)
				sv.selStartY++
			} else if y >= h-1 {
				if sv.ScrollOffset > 0 {
					sv.ScrollDown(1)
					sv.selStartY--
				}
			}
		}
		return true
	}
	if sv.selecting {
		sv.selecting = false
		if sv.selStartX == sv.selEndX && sv.selStartY == sv.selEndY {
			sv.hasSel = false
			return true
		}
		if text := sv.SelectedText(); text != "" {
			_ = clipboard.WriteAll(text)
			// Also emit OSC 52 for remote/SSH/tmux terminals
			b64 := base64.StdEncoding.EncodeToString([]byte(text))
			_, _ = fmt.Fprintf(os.Stderr, "\033]52;c;%s\a", b64)
		}
		return true
	}
	return false
}

// TickAutoScroll scrolls continuously while dragging at the top or bottom edge.
func (sv *ScreenView) TickAutoScroll() bool {
	if !sv.selecting || sv.Screen == nil {
		return false
	}
	_, h := sv.Screen.Size()
	if sv.selEndY <= 0 {
		sv.ScrollUp(1)
		sv.selStartY++
		return true
	}
	if sv.selEndY >= h-1 && sv.ScrollOffset > 0 {
		sv.ScrollDown(1)
		sv.selStartY--
		return true
	}
	return false
}

// ClearSelection removes any active selection highlight.
func (sv *ScreenView) ClearSelection() {
	sv.selecting = false
	sv.hasSel = false
}

func (sv *ScreenView) normalizedSel() (x0, y0, x1, y1 int) {
	x0, y0, x1, y1 = sv.selStartX, sv.selStartY, sv.selEndX, sv.selEndY
	if y0 > y1 || (y0 == y1 && x0 > x1) {
		x0, y0, x1, y1 = x1, y1, x0, y0
	}
	return
}

func (sv *ScreenView) inSelection(x, y int) bool {
	if !sv.hasSel {
		return false
	}
	x0, y0, x1, y1 := sv.normalizedSel()
	if y < y0 || y > y1 {
		return false
	}
	if y0 == y1 {
		return x >= x0 && x <= x1
	}
	if y == y0 {
		return x >= x0
	}
	if y == y1 {
		return x <= x1
	}
	return true
}

// SelectedText extracts the currently highlighted screen text.
func (sv *ScreenView) SelectedText() string {
	if !sv.hasSel || sv.Screen == nil {
		return ""
	}
	w, h := sv.Screen.Size()
	x0, y0, x1, y1 := sv.normalizedSel()
	if y0 < 0 {
		y0 = 0
	}
	if y1 >= h {
		y1 = h - 1
	}
	var lines []string
	for y := y0; y <= y1; y++ {
		sx := 0
		ex := w - 1
		if y == y0 {
			sx = x0
		}
		if y == y1 {
			ex = x1
		}
		if sx < 0 {
			sx = 0
		}
		if ex >= w {
			ex = w - 1
		}
		var sb strings.Builder
		for x := sx; x <= ex; x++ {
			r, _, _, _ := sv.Screen.GetContent(x, y)
			if r == 0 {
				r = ' '
			}
			sb.WriteRune(r)
		}
		lines = append(lines, strings.TrimRight(sb.String(), " "))
	}
	return strings.Join(lines, "\n")
}

// NewScreenView initializes a tcell screen with alternate buffer and mouse support.
func NewScreenView() (*ScreenView, error) {
	s, err := tcell.NewScreen()
	if err != nil {
		return nil, err
	}
	if err := s.Init(); err != nil {
		return nil, err
	}
	s.EnableMouse()
	s.EnablePaste()
	s.Clear()
	return &ScreenView{
		Screen:    s,
		BaseStyle: tcell.StyleDefault,
	}, nil
}

// Close restores the terminal state.
func (sv *ScreenView) Close() {
	if sv.Screen != nil {
		sv.Screen.Fini()
	}
}

// ScrollUp scrolls the transcript view up by n lines.
func (sv *ScreenView) ScrollUp(n int) {
	sv.ScrollOffset += n
}

// ScrollDown scrolls the transcript view down by n lines.
func (sv *ScreenView) ScrollDown(n int) {
	sv.ScrollOffset -= n
	if sv.ScrollOffset < 0 {
		sv.ScrollOffset = 0
	}
}

// ScrollReset jumps back to the bottom of the transcript.
func (sv *ScreenView) ScrollReset() {
	sv.ScrollOffset = 0
}

// LastPromptY returns the screen row where the prompt box started on
// the most recent Render call.
func (sv *ScreenView) LastPromptY() int {
	return sv.lastPromptY
}

// SelectionKey identifies the current text-selection state (for
// draw-change detection by callers).
func (sv *ScreenView) SelectionKey() string {
	return fmt.Sprintf("%t|%t|%d,%d,%d,%d", sv.selecting, sv.hasSel, sv.selStartX, sv.selStartY, sv.selEndX, sv.selEndY)
}

// LogicalLineAtRow returns the logical (unwrapped) transcript line
// index drawn at screen row y on the most recent Render, or -1 if
// that row is prompt/extra chrome (or no frame has been rendered).
func (sv *ScreenView) LogicalLineAtRow(y int) int {
	if y < 0 || y >= len(sv.lastRowLine) {
		return -1
	}
	return sv.lastRowLine[y]
}

// logicalLineForRow maps a flattened wrapped-row index to its
// logical line index using per-line start offsets.
func logicalLineForRow(row int, starts []int) int {
	if row < 0 || len(starts) == 0 {
		return -1
	}
	i := sort.Search(len(starts), func(i int) bool { return starts[i] > row }) - 1
	if i < 0 {
		return -1
	}
	return i
}

// wrapTranscript wraps transcript text with a per-line cache: lines
// unchanged since the last frame reuse their wrapped rows instead of
// being re-parsed from ANSI on every frame. It also returns the
// wrapped-row start offset of each logical line.
func (sv *ScreenView) wrapTranscript(text string, width int) ([][]StyledCell, []int) {
	if width < 1 {
		width = 1
	}
	cacheKey := fmt.Sprintf("%d|%v", width, sv.BaseStyle)
	if sv.wrapCache == nil || sv.wrapCacheKey != cacheKey {
		sv.wrapCache = make(map[string][][]StyledCell)
		sv.wrapCacheKey = cacheKey
		sv.lastWrapText = ""
		sv.lastWrapRows = nil
		sv.lastWrapStarts = nil
	} else if text == sv.lastWrapText && sv.lastWrapRows != nil {
		return sv.lastWrapRows, sv.lastWrapStarts
	}
	const maxWrapTextBytes = 4 * 1024 * 1024
	if len(text) > maxWrapTextBytes {
		tail := text[len(text)-maxWrapTextBytes:]
		if nl := strings.IndexByte(tail, '\n'); nl >= 0 && nl+1 < len(tail) {
			text = tail[nl+1:]
		} else {
			text = tail
		}
	}
	var out [][]StyledCell
	var starts []int
	for _, raw := range strings.Split(text, "\n") {
		starts = append(starts, len(out))
		if rows, ok := sv.wrapCache[raw]; ok {
			out = append(out, rows...)
			continue
		}
		rows := wrapOneLine(ParseANSILine(raw, sv.BaseStyle), width)
		if len(raw) <= 2048 {
			if len(sv.wrapCache) > 20000 {
				sv.wrapCache = make(map[string][][]StyledCell)
			}
			sv.wrapCache[raw] = rows
		}
		out = append(out, rows...)
	}
	sv.lastWrapText = text
	sv.lastWrapRows = out
	sv.lastWrapStarts = starts
	return out, starts
}

// Render draws transcript + prompt + extra (suggestions/spinner/hints) using natural inline flow.
func (sv *ScreenView) Render(transcript string, promptRows [][]StyledCell, extraRows [][]StyledCell, cursorRow, cursorCol int) {
	sv.render(transcript, promptRows, extraRows, cursorRow, cursorCol, 0, nil)
}

// RenderSplit draws the chat UI (transcript + prompt + extra) into the
// left w-sideCols columns and overlays sideRows (ANSI-styled lines) in
// the right sideCols columns from the top of the screen. sideCols <= 0
// falls back to full-width rendering.
func (sv *ScreenView) RenderSplit(transcript string, promptRows [][]StyledCell, extraRows [][]StyledCell, cursorRow, cursorCol, sideCols int, sideRows []string) {
	sv.render(transcript, promptRows, extraRows, cursorRow, cursorCol, sideCols, sideRows)
}

func (sv *ScreenView) render(transcript string, promptRows [][]StyledCell, extraRows [][]StyledCell, cursorRow, cursorCol, sideCols int, sideRows []string) {
	s := sv.Screen
	w, h := s.Size()
	if w < 1 || h < 1 {
		return
	}
	// Auto-detect terminal size drift (even if a resize event was missed) and force a clean sync.
	if sv.lastW != 0 && (w != sv.lastW || h != sv.lastH) {
		s.Sync()
	}
	sv.lastW, sv.lastH = w, h

	s.Clear()

	chatW := w
	if sideCols <= 0 || sideCols >= w {
		sideCols = 0
		sideRows = nil
	} else {
		chatW = w - sideCols
	}

	var tRows [][]StyledCell
	var lineStarts []int
	if transcript != "" {
		tRows, lineStarts = sv.wrapTranscript(transcript, chatW)
	}
	// If the user is scrolled up, compensate for newly appended lines so
	// their viewport stays anchored on the exact text they are reading.
	if sv.ScrollOffset > 0 && len(tRows) > sv.lastTRows && sv.lastTRows > 0 {
		sv.ScrollOffset += len(tRows) - sv.lastTRows
	}
	sv.lastTRows = len(tRows)

	bottomCount := len(promptRows) + len(extraRows)
	availForTranscript := h - bottomCount
	if availForTranscript < 0 {
		availForTranscript = 0
	}

	maxScroll := len(tRows) - availForTranscript
	if maxScroll < 0 {
		maxScroll = 0
	}
	if sv.ScrollOffset > maxScroll {
		sv.ScrollOffset = maxScroll
	}

	var visibleTranscript [][]StyledCell
	visStart := 0
	if len(tRows) <= availForTranscript {
		visibleTranscript = tRows
		sv.ScrollOffset = 0
	} else {
		end := len(tRows) - sv.ScrollOffset
		start := end - availForTranscript
		if start < 0 {
			start = 0
			end = availForTranscript
		}
		visStart = start
		visibleTranscript = tRows[start:end]
	}
	// Reset the row->logical-line map for this frame.
	sv.lastRowLine = make([]int, h)
	for i := range sv.lastRowLine {
		sv.lastRowLine[i] = -1
	}

	// Natural inline flow: rows start at y=0 and prompt sits right below transcript.
	y := 0
	drawRow := func(cells []StyledCell) {
		if y >= h {
			return
		}
		for x, c := range cells {
			if x >= chatW {
				break
			}
			st := c.Style
			if sv.inSelection(x, y) {
				st = st.Reverse(true)
			}
			s.SetContent(x, y, c.R, nil, st)
		}
		y++
	}

	for i, row := range visibleTranscript {
		drawRow(row)
		if y-1 >= 0 && y-1 < len(sv.lastRowLine) {
			sv.lastRowLine[y-1] = logicalLineForRow(visStart+i, lineStarts)
		}
	}
	promptStartY := y
	sv.lastPromptY = promptStartY
	for _, row := range promptRows {
		drawRow(row)
	}
	for _, row := range extraRows {
		drawRow(row)
	}

	// Side pane overlay (e.g. the split-terminal): draw after chat so
	// it owns the right-hand columns from the top of the screen.
	if sideCols > 0 {
		for rowY, line := range sideRows {
			if rowY >= h {
				break
			}
			cells := ParseANSILine(line, sv.BaseStyle)
			for i, c := range cells {
				x := chatW + i
				if x >= w {
					break
				}
				s.SetContent(x, rowY, c.R, nil, c.Style)
			}
		}
	}

	cy := promptStartY + cursorRow
	cx := cursorCol
	if cy >= h {
		cy = h - 1
	}
	if cy < 0 {
		cy = 0
	}
	if cx >= chatW {
		cx = chatW - 1
	}
	if cx < 0 {
		cx = 0
	}
	if !sv.DeferShow {
		s.ShowCursor(cx, cy)
		s.Show()
	}
}
