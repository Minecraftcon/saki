package tui

// touchRegion records screen row bounds for tap-to-focus hit testing.
type touchRegion struct {
	top int // inclusive
	bot int // exclusive
}

func (r touchRegion) contains(y int) bool {
	return r.bot > r.top && y >= r.top && y < r.bot
}

// touchFocusAction returns the focus action for a tap at screen row y:
// "term" to focus the split terminal, "chat" to focus the prompt box,
// or "" if the tap landed outside focusable chrome.
func touchFocusAction(y int, termOpen bool, termRegion, promptRegion touchRegion) string {
	if termOpen && termRegion.contains(y) {
		return "term"
	}
	if promptRegion.contains(y) || (termOpen && y < promptRegion.top) {
		return "chat"
	}
	return ""
}
