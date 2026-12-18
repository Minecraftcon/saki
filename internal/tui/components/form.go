package components

import (
	"fmt"
	"os"
)

// ReadField prompts for a single line of input; Esc or Ctrl+C returns ("", false).
func ReadField(label string) (string, bool) {
	restore := EnterRaw()
	defer restore()

	fmt.Print(label)
	var buf []byte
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
		case '\r', '\n':
			fmt.Print("\n")
			return string(buf), true
		case 127, 8:
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]
				fmt.Print("\b \b")
			}
		default:
			if b[0] >= 32 && b[0] < 127 {
				buf = append(buf, b[0])
				fmt.Printf("%c", b[0])
			}
		}
	}
}
