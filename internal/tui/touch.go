package tui

// touchRegion records screen bounds (columns [left,right) and rows
// [top,bot)) for tap-to-focus hit testing.
type touchRegion struct {
	left  int // inclusive
	right int // exclusive; 0 means unbounded (full width)
	top   int // inclusive
	bot   int // exclusive
}

func (r touchRegion) contains(x, y int) bool {
	if r.bot <= r.top || y < r.top || y >= r.bot {
		return false
	}
	if r.right > r.left && (x < r.left || x >= r.right) {
		return false
	}
	return true
}

// touchFocusAction returns the focus action for a tap at screen cell
// (x, y): "term" to focus the split terminal side pane, "chat" to
// focus the chat/prompt box, or "" if the tap landed outside
// focusable chrome.
func touchFocusAction(x, y int, termOpen bool, termRegion, promptRegion touchRegion) string {
	if termOpen && termRegion.contains(x, y) {
		return "term"
	}
	if promptRegion.contains(x, y) {
		return "chat"
	}
	if termOpen && termRegion.right > termRegion.left && x < termRegion.left {
		return "chat"
	}
	return ""
}
