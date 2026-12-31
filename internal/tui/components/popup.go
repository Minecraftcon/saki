package components

import (
	"fmt"
	"strings"

	"github.com/gdamore/tcell/v2"
)

// ButtonAlign controls horizontal alignment of buttons inside a PopupBubble.
type ButtonAlign int

const (
	AlignLeft ButtonAlign = iota
	AlignCenter
	AlignRight
)

// PopupButton defines one interactive button inside a PopupBubble.
type PopupButton struct {
	Label   string
	Action  string
	Primary bool
}

// PopupBubble is a theme-adaptive centered modal card that dims the underlying
// terminal screen and renders a darker surface with aligned action buttons.
type PopupBubble struct {
	Title             string
	Body              []string
	Buttons           []PopupButton
	Align             ButtonAlign
	MaxWidth          int
	Index             int
	DismissOnBackdrop bool
	OnAction          func(action string)

	boxX, boxY, boxW, boxH int
	btnSpans               []popupBtnSpan
}

type popupBtnSpan struct {
	y, startX, endX int
	idx             int
}

func toTcellRGB(c RGB) tcell.Color {
	return tcell.NewRGBColor(int32(c.R), int32(c.G), int32(c.B))
}

func darkerBubbleBg(t Theme) tcell.Color {
	base := t.TermBgRGB
	if base == (RGB{}) {
		return tcell.NewRGBColor(14, 14, 18)
	}
	return toTcellRGB(blendRGB(base, RGB{0, 0, 0}, 0.45))
}

// DimScreen applies a dim attribute across all existing cells on s so a
// foreground popup bubble stands out cleanly.
func DimScreen(s tcell.Screen) {
	if s == nil {
		return
	}
	w, h := s.Size()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, comb, st, _ := s.GetContent(x, y)
			if r == 0 {
				r = ' '
			}
			s.SetContent(x, y, r, comb, st.Dim(true))
		}
	}
}

// Draw renders the dimmed backdrop and the centered popup bubble onto s.
func (p *PopupBubble) Draw(s tcell.Screen, t Theme) {
	if s == nil {
		return
	}
	DimScreen(s)

	sw, sh := s.Size()
	maxW := p.MaxWidth
	if maxW <= 0 {
		maxW = 56
	}
	if sw-4 < maxW {
		maxW = sw - 4
	}
	if maxW < 20 {
		maxW = sw
	}
	innerW := maxW - 4
	if innerW < 10 {
		innerW = 10
	}

	var wrappedBody []string
	for _, line := range p.Body {
		for _, wline := range wrapPlainText(line, innerW) {
			wrappedBody = append(wrappedBody, wline)
		}
	}

	// Layout buttons into rows so narrow screens wrap cleanly.
	type btnItem struct {
		idx int
		txt string
		w   int
	}
	var btnRows [][]btnItem
	if len(p.Buttons) > 0 {
		var curRow []btnItem
		curW := 0
		for i, b := range p.Buttons {
			txt := fmt.Sprintf("[ %s ]", b.Label)
			bw := len([]rune(txt))
			gap := 0
			if len(curRow) > 0 {
				gap = 2
			}
			if len(curRow) > 0 && curW+gap+bw > innerW {
				btnRows = append(btnRows, curRow)
				curRow = nil
				curW = 0
				gap = 0
			}
			curRow = append(curRow, btnItem{idx: i, txt: txt, w: bw})
			curW += gap + bw
		}
		if len(curRow) > 0 {
			btnRows = append(btnRows, curRow)
		}
	}
	btnRowCount := 0
	if len(btnRows) > 0 {
		btnRowCount = 1 + len(btnRows) // 1 spacer + button rows
	}
	titleRows := 0
	if p.Title != "" {
		titleRows = 2 // title + blank line
	}

	boxH := 2 + titleRows + len(wrappedBody) + btnRowCount
	if boxH > sh-2 && sh > 4 {
		boxH = sh - 2
	}
	boxW := maxW
	boxX := (sw - boxW) / 2
	boxY := (sh - boxH) / 2
	if boxX < 0 {
		boxX = 0
	}
	if boxY < 0 {
		boxY = 0
	}
	p.boxX, p.boxY, p.boxW, p.boxH = boxX, boxY, boxW, boxH

	bg := darkerBubbleBg(t)
	fg := toTcellRGB(t.BoldRGB)
	if t.BoldRGB == (RGB{}) {
		fg = tcell.ColorWhite
	}
	accentFg := toTcellRGB(t.AccentRGB)
	if t.AccentRGB == (RGB{}) {
		accentFg = tcell.ColorAqua
	}
	borderFg := toTcellRGB(t.BorderRGB)
	if t.BorderRGB == (RGB{}) {
		borderFg = tcell.ColorGray
	}
	dimFg := toTcellRGB(t.DimRGB)
	if t.DimRGB == (RGB{}) {
		dimFg = tcell.ColorSilver
	}

	baseSt := tcell.StyleDefault.Background(bg).Foreground(fg)
	borderSt := tcell.StyleDefault.Background(bg).Foreground(borderFg)
	titleSt := tcell.StyleDefault.Background(bg).Foreground(accentFg).Bold(true)
	dimSt := tcell.StyleDefault.Background(bg).Foreground(dimFg)

	// Fill box background and border.
	for y := 0; y < boxH; y++ {
		for x := 0; x < boxW; x++ {
			ch := ' '
			st := baseSt
			switch {
			case y == 0 && x == 0:
				ch, st = '┌', borderSt
			case y == 0 && x == boxW-1:
				ch, st = '┐', borderSt
			case y == boxH-1 && x == 0:
				ch, st = '└', borderSt
			case y == boxH-1 && x == boxW-1:
				ch, st = '┘', borderSt
			case y == 0 || y == boxH-1:
				ch, st = '─', borderSt
			case x == 0 || x == boxW-1:
				ch, st = '│', borderSt
			}
			s.SetContent(boxX+x, boxY+y, ch, nil, st)
		}
	}

	putStr := func(x, y int, text string, st tcell.Style) {
		col := x
		for _, r := range text {
			if col >= boxX+boxW-2 {
				break
			}
			s.SetContent(col, y, r, nil, st)
			col++
		}
	}

	addSt := tcell.StyleDefault.Background(bg).Foreground(accentFg)
	if t.DiffAddFg != "" {
		if cells := ParseANSILine(t.DiffAddBg+t.DiffAddFg+"x"+Reset, baseSt); len(cells) > 0 {
			addSt = cells[0].Style
		}
	}
	delFg := toTcellRGB(t.ErrorRGB)
	if t.ErrorRGB == (RGB{}) {
		delFg = tcell.ColorRed
	}
	delSt := tcell.StyleDefault.Background(bg).Foreground(delFg)
	if t.DiffDelFg != "" {
		if cells := ParseANSILine(t.DiffDelBg+t.DiffDelFg+"x"+Reset, baseSt); len(cells) > 0 {
			delSt = cells[0].Style
		}
	}

	cy := boxY + 1
	if p.Title != "" && cy < boxY+boxH-1 {
		putStr(boxX+2, cy, clampRunes(p.Title, innerW), titleSt)
		cy += 2
	}
	for _, line := range wrappedBody {
		if cy >= boxY+boxH-1-btnRowCount {
			break
		}
		st := dimSt
		if strings.HasPrefix(line, "+ ") {
			st = addSt
		} else if strings.HasPrefix(line, "- ") {
			st = delSt
		}
		putStr(boxX+2, cy, line, st)
		cy++
	}

	p.btnSpans = nil
	if len(btnRows) > 0 && boxY+boxH-2 > boxY {
		if p.Index < 0 {
			p.Index = 0
		}
		if p.Index >= len(p.Buttons) {
			p.Index = len(p.Buttons) - 1
		}
		firstBtnY := boxY + boxH - 1 - len(btnRows)
		for ri, row := range btnRows {
			by := firstBtnY + ri
			if by <= boxY || by >= boxY+boxH-1 {
				continue
			}
			totalW := 0
			for j, it := range row {
				totalW += it.w
				if j > 0 {
					totalW += 2
				}
			}
			startX := boxX + 2
			switch p.Align {
			case AlignCenter:
				if innerW > totalW {
					startX = boxX + 2 + (innerW-totalW)/2
				}
			case AlignRight:
				if innerW > totalW {
					startX = boxX + 2 + (innerW - totalW)
				}
			}
			cx := startX
			for _, it := range row {
				st := baseSt
				if it.idx == p.Index {
					st = tcell.StyleDefault.Background(accentFg).Foreground(bg).Bold(true)
				} else if p.Buttons[it.idx].Primary {
					st = tcell.StyleDefault.Background(bg).Foreground(accentFg).Bold(true)
				}
				putStr(cx, by, it.txt, st)
				p.btnSpans = append(p.btnSpans, popupBtnSpan{
					y:      by,
					startX: cx,
					endX:   cx + it.w,
					idx:    it.idx,
				})
				cx += it.w + 2
			}
		}
	}
}

// HandleEvent processes a key or mouse event, returning (action, done).
func (p *PopupBubble) HandleEvent(ev tcell.Event) (action string, done bool) {
	switch e := ev.(type) {
	case *tcell.EventMouse:
		if e.Buttons()&tcell.Button1 == 0 {
			return "", false
		}
		mx, my := e.Position()
		for _, sp := range p.btnSpans {
			if my == sp.y && mx >= sp.startX && mx < sp.endX {
				p.Index = sp.idx
				return p.Buttons[sp.idx].Action, true
			}
		}
		if p.DismissOnBackdrop {
			inside := mx >= p.boxX && mx < p.boxX+p.boxW && my >= p.boxY && my < p.boxY+p.boxH
			if !inside {
				return "", true
			}
		}
	case *tcell.EventKey:
		switch e.Key() {
		case tcell.KeyEscape, tcell.KeyCtrlC:
			return "", true
		case tcell.KeyLeft, tcell.KeyBacktab:
			if len(p.Buttons) > 0 {
				p.Index = (p.Index - 1 + len(p.Buttons)) % len(p.Buttons)
			}
		case tcell.KeyRight, tcell.KeyTab:
			if len(p.Buttons) > 0 {
				p.Index = (p.Index + 1) % len(p.Buttons)
			}
		case tcell.KeyEnter:
			if len(p.Buttons) > 0 && p.Index >= 0 && p.Index < len(p.Buttons) {
				return p.Buttons[p.Index].Action, true
			}
			return "", true
		case tcell.KeyRune:
			r := e.Rune()
			switch {
			case r == ' ':
				if len(p.Buttons) > 0 && p.Index >= 0 && p.Index < len(p.Buttons) {
					return p.Buttons[p.Index].Action, true
				}
				return "", true
			case r == 'h' || r == 'H':
				if len(p.Buttons) > 0 {
					p.Index = (p.Index - 1 + len(p.Buttons)) % len(p.Buttons)
				}
			case r == 'l' || r == 'L':
				if len(p.Buttons) > 0 {
					p.Index = (p.Index + 1) % len(p.Buttons)
				}
			case r >= '1' && r <= '9':
				idx := int(r - '1')
				if idx < len(p.Buttons) {
					p.Index = idx
					return p.Buttons[idx].Action, true
				}
			}
		}
	}
	return "", false
}

// TcellPopupBubble runs a modal PopupBubble loop on s until a button is
// activated or dismissed, returning the chosen button's Action (or "").
func TcellPopupBubble(s tcell.Screen, p *PopupBubble) string {
	if s == nil || p == nil {
		return ""
	}
	for {
		p.Draw(s, currentOverlayTheme())
		s.HideCursor()
		s.Show()

		ev := pollOverlayEvent(s)
		if ev == nil {
			return ""
		}
		if _, ok := ev.(*tcell.EventResize); ok {
			s.Sync()
			continue
		}
		if act, done := p.HandleEvent(ev); done {
			return act
		}
	}
}

func wrapPlainText(s string, width int) []string {
	if width <= 0 || len([]rune(s)) <= width {
		return []string{s}
	}
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}
	var out []string
	cur := words[0]
	for _, w := range words[1:] {
		if len([]rune(cur))+1+len([]rune(w)) <= width {
			cur += " " + w
		} else {
			out = append(out, cur)
			cur = w
		}
	}
	out = append(out, cur)
	return out
}
