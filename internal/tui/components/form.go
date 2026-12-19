package components

import (
	"fmt"
	"os"
)

// ReadField prompts for a single line of input; Esc or Ctrl+C returns ("", false).
func ReadField(label string) (string, bool) {
	return ReadFieldWithHint(label, "")
}

// ReadFieldWithHint prompts for a single line of input with a muted grey hint (Tab to accept).
func ReadFieldWithHint(label, hint string) (string, bool) {
	restore := EnterRaw()
	defer restore()

	render := func(buf []byte) {
		fmt.Printf("\r\033[K%s%s", label, string(buf))
		if len(buf) == 0 && hint != "" {
			fmt.Printf("%s%s%s", Dim, hint, Reset)
			fmt.Printf("\r\033[%dC", len(label))
		}
	}

	var buf []byte
	render(buf)
	b := make([]byte, 1)
	for {
		n, err := os.Stdin.Read(b)
		if err != nil || n == 0 {
			return string(buf), false
		}
		switch b[0] {
		case 3, 27:
			fmt.Print("\n")
			return "", false
		case '\t':
			if len(buf) == 0 && hint != "" {
				buf = []byte(hint)
				render(buf)
			}
		case '\r', '\n':
			fmt.Print("\n")
			return string(buf), true
		case 127, 8:
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]
				render(buf)
			}
		default:
			if b[0] >= 32 && b[0] < 127 {
				buf = append(buf, b[0])
				render(buf)
			}
		}
	}
}
