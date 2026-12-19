package components

import (
	"os"
	"os/exec"
	"strings"
)

// OpenEditor opens $VISUAL / $EDITOR (fallback nano/vi) with initial text and returns the edited result.
func OpenEditor(initial string) (string, error) {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		if _, err := exec.LookPath("nano"); err == nil {
			editor = "nano"
		} else {
			editor = "vi"
		}
	}

	tmp, err := os.CreateTemp("", "saki-prompt-*.md")
	if err != nil {
		return initial, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if initial != "" {
		_, _ = tmp.WriteString(initial)
	}
	_ = tmp.Close()

	parts := strings.Fields(editor)
	cmd := exec.Command(parts[0], append(parts[1:], tmpPath)...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return initial, err
	}

	data, err := os.ReadFile(tmpPath)
	if err != nil {
		return initial, err
	}
	return strings.TrimRight(string(data), "\r\n"), nil
}
