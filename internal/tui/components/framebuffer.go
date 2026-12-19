package components

import (
	"fmt"
	"strings"
)

// FrameBuffer renders a multi-line region in-place by diffing against the previous frame.
type FrameBuffer struct {
	prevLines     []string
	prevCursorRow int
}

// NewFrameBuffer creates a new FrameBuffer.
func NewFrameBuffer() *FrameBuffer {
	return &FrameBuffer{}
}

// Render updates the terminal with lines and positions the cursor at (cursorRow, cursorCol).
func (fb *FrameBuffer) Render(lines []string, cursorRow, cursorCol int) {
	if fb.prevCursorRow > 0 {
		fmt.Printf("\033[%dA", fb.prevCursorRow)
	}
	fmt.Print("\r")

	maxLines := len(lines)
	if len(fb.prevLines) > maxLines {
		maxLines = len(fb.prevLines)
	}

	var out strings.Builder
	for i := 0; i < maxLines; i++ {
		if i > 0 {
			out.WriteByte('\n')
		}
		var cur string
		if i < len(lines) {
			cur = lines[i]
		}
		var prev string
		if i < len(fb.prevLines) {
			prev = fb.prevLines[i]
		}
		if cur != prev || i >= len(fb.prevLines) {
			out.WriteString("\r\033[K")
			out.WriteString(cur)
		}
	}
	fmt.Print(out.String())

	endRow := maxLines - 1
	if endRow < 0 {
		endRow = 0
	}
	if up := endRow - cursorRow; up > 0 {
		fmt.Printf("\033[%dA", up)
	}
	if cursorCol > 0 {
		fmt.Printf("\r\033[%dC", cursorCol)
	} else {
		fmt.Print("\r")
	}

	fb.prevLines = append([]string(nil), lines...)
	fb.prevCursorRow = cursorRow
}

// Clear erases the rendered region and resets the buffer state.
func (fb *FrameBuffer) Clear() {
	if fb.prevCursorRow > 0 {
		fmt.Printf("\033[%dA", fb.prevCursorRow)
	}
	fmt.Print("\r\033[J")
	fb.prevLines = nil
	fb.prevCursorRow = 0
}
