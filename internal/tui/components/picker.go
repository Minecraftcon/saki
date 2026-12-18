package components

import (
	"fmt"
	"os"
	"strings"
)

// SinglePicker is a reusable searchable single-select list component.
func SinglePicker(title string, items []string) int {
	if len(items) == 0 {
		return -1
	}
	restore := EnterRaw()
	defer restore()

	var query []byte
	selected := 0
	lastLines := 0

	filter := func() []int {
		q := strings.ToLower(string(query))
		var idx []int
		for i, item := range items {
			if q == "" || strings.Contains(strings.ToLower(item), q) {
				idx = append(idx, i)
			}
		}
		return idx
	}

	render := func() {
		if lastLines > 0 {
			fmt.Printf("\033[%dA", lastLines)
		}
		if len(query) > 0 {
			fmt.Printf("\r\033[J%s%s%s %s/ %s%s", Bold, title, Reset, Dim, string(query), Reset)
		} else {
			fmt.Printf("\r\033[J%s%s%s", Bold, title, Reset)
		}

		matches := filter()
		if len(matches) == 0 {
			fmt.Printf("\n %s(no matches)%s", Dim, Reset)
			lastLines = 1
			return
		}
		if selected >= len(matches) {
			selected = len(matches) - 1
		}
		if selected < 0 {
			selected = 0
		}

		const maxVisible = 8
		start := 0
		if selected >= maxVisible {
			start = selected - maxVisible + 1
		}
		end := start + maxVisible
		if end > len(matches) {
			end = len(matches)
		}

		lines := 0
		for i := start; i < end; i++ {
			item := items[matches[i]]
			if i == selected {
				fmt.Printf("\n > %s%s%s", Bold, item, Reset)
			} else {
				fmt.Printf("\n - %s%s%s", Dim, item, Reset)
			}
			lines++
		}
		if rem := len(matches) - end; rem > 0 {
			fmt.Printf("\n %s(%d more ...)%s", Dim, rem, Reset)
			lines++
		}
		lastLines = lines
	}

	render()

	b := make([]byte, 3)
	for {
		n, err := os.Stdin.Read(b[:1])
		if err != nil || n == 0 {
			return -1
		}
		ch := b[0]
		switch ch {
		case 3: // Ctrl+C
			fmt.Print("\n\n")
			return -1
		case '\r', '\n':
			matches := filter()
			if lastLines > 0 {
				fmt.Printf("\033[%dA", lastLines)
			}
			fmt.Print("\r\033[J")
			if len(matches) == 0 {
				return -1
			}
			return matches[selected]
		case 127, 8:
			if len(query) > 0 {
				query = query[:len(query)-1]
				selected = 0
			}
		case 27:
			_, _ = os.Stdin.Read(b[1:2])
			if b[1] == '[' {
				_, _ = os.Stdin.Read(b[2:3])
				matches := filter()
				switch b[2] {
				case 'A':
					if selected > 0 {
						selected--
					}
				case 'B':
					if selected < len(matches)-1 {
						selected++
					}
				}
			} else {
				if lastLines > 0 {
					fmt.Printf("\033[%dA", lastLines)
				}
				fmt.Print("\r\033[J")
				return -1
			}
		default:
			if ch >= 32 && ch < 127 {
				query = append(query, ch)
				selected = 0
			}
		}
		render()
	}
}

// MultiPicker is a reusable searchable multi-select checklist component.
func MultiPicker(title string, items []string, preselected map[string]bool) []string {
	if len(items) == 0 {
		return nil
	}
	restore := EnterRaw()
	defer restore()

	checked := make([]bool, len(items))
	for i, item := range items {
		if preselected != nil && preselected[item] {
			checked[i] = true
		}
	}

	var query []byte
	selected := 0
	lastLines := 0

	filter := func() []int {
		q := strings.ToLower(string(query))
		var idx []int
		for i, item := range items {
			if q == "" || strings.Contains(strings.ToLower(item), q) {
				idx = append(idx, i)
			}
		}
		return idx
	}

	render := func() {
		if lastLines > 0 {
			fmt.Printf("\033[%dA", lastLines)
		}
		if len(query) > 0 {
			fmt.Printf("\r\033[J%s%s%s %s/ %s%s", Bold, title, Reset, Dim, string(query), Reset)
		} else {
			fmt.Printf("\r\033[J%s%s%s", Bold, title, Reset)
		}

		matches := filter()
		if len(matches) == 0 {
			fmt.Printf("\n %s(no matches)%s", Dim, Reset)
			lastLines = 1
			return
		}
		if selected >= len(matches) {
			selected = len(matches) - 1
		}
		if selected < 0 {
			selected = 0
		}

		const maxVisible = 10
		start := 0
		if selected >= maxVisible {
			start = selected - maxVisible + 1
		}
		end := start + maxVisible
		if end > len(matches) {
			end = len(matches)
		}

		lines := 0
		for i := start; i < end; i++ {
			origIdx := matches[i]
			mark := "[ ]"
			if checked[origIdx] {
				mark = "[x]"
			}
			if i == selected {
				fmt.Printf("\n > %s%s %s%s", Bold, mark, items[origIdx], Reset)
			} else {
				fmt.Printf("\n - %s%s %s%s", Dim, mark, items[origIdx], Reset)
			}
			lines++
		}
		if rem := len(matches) - end; rem > 0 {
			fmt.Printf("\n %s(%d more ...)%s", Dim, rem, Reset)
			lines++
		}
		lastLines = lines
	}

	render()

	b := make([]byte, 3)
	for {
		n, err := os.Stdin.Read(b[:1])
		if err != nil || n == 0 {
			return nil
		}
		ch := b[0]
		switch ch {
		case 3:
			fmt.Print("\n\n")
			return nil
		case ' ':
			matches := filter()
			if len(matches) > 0 && selected < len(matches) {
				checked[matches[selected]] = !checked[matches[selected]]
			}
		case '\r', '\n':
			if lastLines > 0 {
				fmt.Printf("\033[%dA", lastLines)
			}
			fmt.Print("\r\033[J")
			var out []string
			for i, item := range items {
				if checked[i] {
					out = append(out, item)
				}
			}
			return out
		case 127, 8:
			if len(query) > 0 {
				query = query[:len(query)-1]
				selected = 0
			}
		case 27:
			_, _ = os.Stdin.Read(b[1:2])
			if b[1] == '[' {
				_, _ = os.Stdin.Read(b[2:3])
				matches := filter()
				switch b[2] {
				case 'A':
					if selected > 0 {
						selected--
					}
				case 'B':
					if selected < len(matches)-1 {
						selected++
					}
				}
			} else {
				if lastLines > 0 {
					fmt.Printf("\033[%dA", lastLines)
				}
				fmt.Print("\r\033[J")
				return nil
			}
		default:
			if ch >= 32 && ch < 127 {
				query = append(query, ch)
				selected = 0
			}
		}
		render()
	}
}
