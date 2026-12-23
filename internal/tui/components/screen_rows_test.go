package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestLogicalLineAtRow(t *testing.T) {
	s := simScreen(t) // 40x20
	sv := &ScreenView{Screen: s, BaseStyle: tcell.StyleDefault}
	long := strings.Repeat("A", 46) // wraps at width 40 into 2 rows
	sv.Render("short\n"+long+"\nthird", nil, nil, 0, 0)

	cases := map[int]int{
		0:   0,  // "short"
		1:   1,  // long line, first wrapped row
		2:   1,  // long line, second wrapped row
		3:   2,  // "third"
		4:   -1, // below transcript
		100: -1, // out of range
		-1:  -1, // negative
	}
	for y, want := range cases {
		if got := sv.LogicalLineAtRow(y); got != want {
			t.Errorf("LogicalLineAtRow(%d) = %d, want %d", y, got, want)
		}
	}
}
