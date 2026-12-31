package components

import (
	"os"
	"os/exec"
	"strings"
)

const (
	Dim   = "\033[2m"
	Bold  = "\033[1m"
	Reset = "\033[0m"
)

// EnterRaw puts stdin into raw/cbreak mode and returns a restore function.
func EnterRaw() func() {
	cmd := exec.Command("stty", "-g")
	cmd.Stdin = os.Stdin
	out, err := cmd.Output()
	if err != nil {
		return func() {}
	}
	state := strings.TrimSpace(string(out))

	raw := exec.Command("stty", "-echo", "-icanon", "-isig", "min", "1", "time", "0")
	raw.Stdin = os.Stdin
	_ = raw.Run()

	return func() {
		if state == "" {
			return
		}
		rst := exec.Command("stty", state)
		rst.Stdin = os.Stdin
		_ = rst.Run()
	}
}
