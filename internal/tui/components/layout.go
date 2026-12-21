package components

// ScreenLayout describes how a piece of TUI chrome should adapt to
// the current terminal size. It is the single mobile-screen
// autoscaler used by the overlays and forms: compute it once per
// draw from the live screen size and let every component derive
// its padding, stacking mode, and visible-row budget from the
// same breakpoints instead of hard-coding their own widths.
//
// Breakpoints (Termux on a phone is typically 36x18 to 48x24):
//
//	Compact: width < 60  — labels stack above inputs, hints shrink,
//	                      titles/labels clamp to the safe inner width
//	Tiny:    width < 44  — Compact, plus zero horizontal padding
//	Short:   height < 18 — only a few body rows fit; scroll to focus
//
// Compact and Short are independent (a wide-but-short terminal is
// Short but not Compact, and vice versa). Negative sizes are
// clamped to zero.
type ScreenLayout struct {
	Width   int
	Height  int
	Compact bool
	Tiny    bool
	Short   bool
}

// Layout breakpoints, in terminal cells.
const (
	CompactWidthThreshold = 60
	TinyWidthThreshold    = 44
	ShortHeightThreshold  = 18
)

// ComputeScreenLayout returns the layout for a terminal of w columns
// and h rows.
func ComputeScreenLayout(w, h int) ScreenLayout {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return ScreenLayout{
		Width:   w,
		Height:  h,
		Compact: w < CompactWidthThreshold,
		Tiny:    w < TinyWidthThreshold,
		Short:   h < ShortHeightThreshold,
	}
}

// NewScreenLayout is an alias for ComputeScreenLayout.
func NewScreenLayout(w, h int) ScreenLayout {
	return ComputeScreenLayout(w, h)
}

// LayoutForWidth returns the layout for width-only contexts (the
// inline quick menus render under the chatbox and only know the
// terminal width). Height is left zero and Short is false: the
// height is unknown, not short.
func LayoutForWidth(w int) ScreenLayout {
	if w < 0 {
		w = 0
	}
	return ScreenLayout{
		Width:   w,
		Compact: w < CompactWidthThreshold,
		Tiny:    w < TinyWidthThreshold,
	}
}

// LabelLayoutMode is how field labels relate to their inputs.
type LabelLayoutMode int

const (
	// LabelSideBySide puts the label and the input on one row
	// (the desktop layout).
	LabelSideBySide LabelLayoutMode = iota
	// LabelStacked puts the label on its own row above the input,
	// giving the input the full width (the mobile layout).
	LabelStacked
)

func (m LabelLayoutMode) String() string {
	if m == LabelStacked {
		return "stacked"
	}
	return "side-by-side"
}

// StackedLabels reports whether labels should stack above inputs:
// on Compact widths (which include Tiny).
func (l ScreenLayout) StackedLabels() bool { return l.Compact }

// SideBySideLabels reports whether labels and inputs share a row.
func (l ScreenLayout) SideBySideLabels() bool { return !l.StackedLabels() }

// LabelLayout returns the label/input arrangement for this size.
func (l ScreenLayout) LabelLayout() LabelLayoutMode {
	if l.StackedLabels() {
		return LabelStacked
	}
	return LabelSideBySide
}

// Padding is the recommended horizontal padding on each side, in
// cells: generous on desktop, tight on Compact, zero on Tiny so
// every column carries content on a phone screen.
func (l ScreenLayout) Padding() int {
	switch {
	case l.Tiny:
		return 0
	case l.Compact:
		return 1
	default:
		return 2
	}
}

// InnerWidth is the safe content width after padding on both
// sides. Lines built to at most InnerWidth visible cells never
// touch either screen edge. It is 0 for a zero-width layout.
func (l ScreenLayout) InnerWidth() int {
	if l.Width <= 0 {
		return 0
	}
	inner := l.Width - 2*l.Padding()
	if inner < 0 {
		return 0
	}
	return inner
}

// SafeWidth is an alias for InnerWidth.
func (l ScreenLayout) SafeWidth() int { return l.InnerWidth() }

// VisibleRows returns how many rows are available for a body or
// list after reserving reserved rows (header, footer, ...). It is
// at least 1 whenever the screen has any height at all, so a
// picker always shows its selection even on a 2-row terminal,
// and 0 for a height-less (width-only) layout.
func (l ScreenLayout) VisibleRows(reserved int) int {
	if l.Height <= 0 {
		return 0
	}
	if reserved < 0 {
		reserved = 0
	}
	if v := l.Height - reserved; v >= 1 {
		return v
	}
	return 1
}

// PickerRows is the number of list rows a full-screen picker can
// show: the screen height minus the header row, the trailing
// "(n more ...)" row, and one spare row.
func (l ScreenLayout) PickerRows() int { return l.VisibleRows(3) }

// ClampLine truncates s to at most max visible cells (ANSI escape
// sequences do not count and are never sliced), appending an
// ellipsis when anything was cut. A line that already fits —
// including one exactly max cells wide — is returned unchanged,
// and a non-positive max yields "".
func ClampLine(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if visibleLen(s) <= max {
		return s
	}
	return ClampANSI(s, max)
}

// Fit clamps s to the safe inner width (see InnerWidth).
func (l ScreenLayout) Fit(s string) string {
	return ClampLine(s, l.InnerWidth())
}

// FitToWidth clamps s to at most max visible cells.
func (l ScreenLayout) FitToWidth(s string, max int) string {
	return ClampLine(s, max)
}

// FitToScreen clamps s to the full screen width (no padding
// reserved).
func (l ScreenLayout) FitToScreen(s string) string {
	return ClampLine(s, l.Width)
}

// ClampScrollOffset clamps a vertical scroll offset to the range
// that keeps a totalRows-tall body inside a viewportRows-tall
// viewport. Fully-visible bodies always get offset 0.
func ClampScrollOffset(scroll, totalRows, viewportRows int) int {
	if scroll < 0 || totalRows <= viewportRows || viewportRows <= 0 {
		return 0
	}
	if max := totalRows - viewportRows; scroll > max {
		return max
	}
	return scroll
}

// ScrollToVisible returns the scroll offset closest to current
// that keeps focusRow inside [offset, offset+viewportRows). The
// offset only moves when the focused row would otherwise be out
// of view, so navigating through a scrolling body does not make
// it jump around.
func ScrollToVisible(focusRow, totalRows, viewportRows, current int) int {
	if viewportRows <= 0 {
		return 0
	}
	offset := ClampScrollOffset(current, totalRows, viewportRows)
	if focusRow < offset {
		offset = focusRow
	} else if focusRow >= offset+viewportRows {
		offset = focusRow - viewportRows + 1
	}
	return ClampScrollOffset(offset, totalRows, viewportRows)
}

// ScrollToVisible is ScrollToVisible for this layout, taking the
// viewport height from VisibleRows(reserved).
func (l ScreenLayout) ScrollToVisible(focusRow, totalRows, current, reserved int) int {
	return ScrollToVisible(focusRow, totalRows, l.VisibleRows(reserved), current)
}
