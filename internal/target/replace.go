package target

import (
	"fmt"
	"strings"
)

// ReplacementSpec describes a single edit inside multi_replace_in_file.
type ReplacementSpec struct {
	Target      string `json:"target"`
	Replacement string `json:"replacement"`
	ReplaceAll  bool   `json:"replace_all,omitempty"`
}

// ReplacementOutcome reports the result of applying one ReplacementSpec.
type ReplacementOutcome struct {
	Index   int // 1-based
	Applied int
	Mode    string // "exact", "trimmed", "indent-flex"
	Err     string
}

// ApplyReplacements applies each replacement independently (no full-batch
// abort). It returns the updated content, total applied edits, a combined
// diff string, and per-item outcomes.
func ApplyReplacements(content string, reps []ReplacementSpec) (string, int, string, []ReplacementOutcome) {
	outcomes := make([]ReplacementOutcome, 0, len(reps))
	var diffBuf strings.Builder
	total := 0

	for i, rep := range reps {
		res := ReplacementOutcome{Index: i + 1}
		if rep.Target == "" {
			res.Err = "empty target"
			outcomes = append(outcomes, res)
			continue
		}

		updated, count, mode, errMsg := applySingleReplacement(content, rep)
		if errMsg != "" {
			res.Err = errMsg
			outcomes = append(outcomes, res)
			continue
		}

		if total > 0 {
			diffBuf.WriteString("···\n")
		}
		diffBuf.WriteString(buildContextDiff(content, rep.Target, rep.Replacement, 2))
		content = updated
		res.Applied = count
		res.Mode = mode
		total += count
		outcomes = append(outcomes, res)
	}

	return content, total, strings.TrimSpace(diffBuf.String()), outcomes
}

func applySingleReplacement(content string, rep ReplacementSpec) (string, int, string, string) {
	// 1. Exact match
	if count := strings.Count(content, rep.Target); count > 0 {
		if count > 1 && !rep.ReplaceAll {
			lines := findMatchLines(content, rep.Target)
			return "", 0, "", fmt.Sprintf("ambiguous target (%d matches at lines %s); add more context or set replace_all: true", count, formatLineNums(lines))
		}
		if rep.ReplaceAll {
			return strings.ReplaceAll(content, rep.Target, rep.Replacement), count, "exact", ""
		}
		return strings.Replace(content, rep.Target, rep.Replacement, 1), 1, "exact", ""
	}

	// 2. Line-trimmed match (normalizes \r\n -> \n and trims trailing spaces)
	if start, end, matches := findNormalizedWindow(content, rep.Target, trimRightLines); len(matches) > 0 {
		if len(matches) > 1 && !rep.ReplaceAll {
			return "", 0, "", fmt.Sprintf("ambiguous target (%d trimmed matches at lines %s); add more context or set replace_all: true", len(matches), formatLineNums(matches))
		}
		lines := splitKeepLF(content)
		updated := replaceLineSpan(lines, start, end, rep.Replacement, false)
		return updated, 1, "trimmed", ""
	}

	// 3. Indentation-flexible match
	if start, end, matches := findNormalizedWindow(content, rep.Target, stripCommonIndent); len(matches) > 0 {
		if len(matches) > 1 && !rep.ReplaceAll {
			return "", 0, "", fmt.Sprintf("ambiguous target (%d indent-flex matches at lines %s); add more context or set replace_all: true", len(matches), formatLineNums(matches))
		}
		lines := splitKeepLF(content)
		updated := replaceLineSpan(lines, start, end, rep.Replacement, true)
		return updated, 1, "indent-flex", ""
	}

	// Actionable error with closest matching window
	if hint := closestMatchHint(content, rep.Target); hint != "" {
		return "", 0, "", "target not found; " + hint
	}
	return "", 0, "", "target not found"
}

func findMatchLines(content, target string) []int {
	var out []int
	offset := 0
	for {
		idx := strings.Index(content[offset:], target)
		if idx < 0 {
			break
		}
		pos := offset + idx
		line := strings.Count(content[:pos], "\n") + 1
		out = append(out, line)
		offset = pos + len(target)
	}
	return out
}

func formatLineNums(nums []int) string {
	if len(nums) == 0 {
		return "?"
	}
	maxShow := 6
	var parts []string
	for i, n := range nums {
		if i >= maxShow {
			parts = append(parts, fmt.Sprintf("…+%d more", len(nums)-maxShow))
			break
		}
		parts = append(parts, fmt.Sprintf("%d", n))
	}
	return strings.Join(parts, ", ")
}

func splitKeepLF(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Split(s, "\n")
}

func trimRightLines(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimRight(l, " \t\r")
	}
	return out
}

func leadingIndent(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' && s[i] != '\t' {
			return s[:i]
		}
	}
	return s
}

func stripCommonIndent(lines []string) []string {
	minIndent := -1
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		ind := len(leadingIndent(l))
		if minIndent < 0 || ind < minIndent {
			minIndent = ind
		}
	}
	if minIndent <= 0 {
		return trimRightLines(lines)
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		trimmed := strings.TrimRight(l, " \t\r")
		if len(trimmed) >= minIndent {
			out[i] = trimmed[minIndent:]
		} else {
			out[i] = trimmed
		}
	}
	return out
}

func findNormalizedWindow(content, target string, norm func([]string) []string) (int, int, []int) {
	cLines := splitKeepLF(content)
	tLines := splitKeepLF(target)
	if len(tLines) == 0 || len(tLines) > len(cLines) {
		return 0, 0, nil
	}
	nTarget := norm(tLines)
	var matches []int
	firstStart, firstEnd := 0, 0
	for i := 0; i <= len(cLines)-len(tLines); i++ {
		window := norm(cLines[i : i+len(tLines)])
		eq := true
		for j := range nTarget {
			if window[j] != nTarget[j] {
				eq = false
				break
			}
		}
		if eq {
			if len(matches) == 0 {
				firstStart = i
				firstEnd = i + len(tLines)
			}
			matches = append(matches, i+1)
		}
	}
	return firstStart, firstEnd, matches
}

func replaceLineSpan(cLines []string, start, end int, replacement string, reindent bool) string {
	rLines := splitKeepLF(replacement)
	if reindent {
		fileIndent := ""
		for i := start; i < end; i++ {
			if strings.TrimSpace(cLines[i]) != "" {
				fileIndent = leadingIndent(cLines[i])
				break
			}
		}
		repStripped := stripCommonIndent(rLines)
		for i, l := range repStripped {
			if strings.TrimSpace(l) != "" {
				rLines[i] = fileIndent + l
			} else {
				rLines[i] = ""
			}
		}
	}
	out := make([]string, 0, len(cLines)-(end-start)+len(rLines))
	out = append(out, cLines[:start]...)
	out = append(out, rLines...)
	out = append(out, cLines[end:]...)
	return strings.Join(out, "\n")
}

func closestMatchHint(content, target string) string {
	cLines := splitKeepLF(content)
	tLines := splitKeepLF(target)
	if len(cLines) == 0 || len(tLines) == 0 {
		return ""
	}
	win := len(tLines)
	if win > len(cLines) {
		win = len(cLines)
	}
	if win > 5 {
		win = 5
	}
	tNorm := make([]string, len(tLines))
	for i, l := range tLines {
		tNorm[i] = strings.TrimSpace(l)
	}

	bestScore := 0
	bestStart := 0
	for i := 0; i <= len(cLines)-win; i++ {
		score := 0
		for j := 0; j < win; j++ {
			cl := strings.TrimSpace(cLines[i+j])
			if cl == "" {
				continue
			}
			for _, tl := range tNorm {
				if tl != "" && (cl == tl || strings.Contains(cl, tl) || strings.Contains(tl, cl)) {
					score++
					break
				}
			}
		}
		if score > bestScore {
			bestScore = score
			bestStart = i
		}
	}
	if bestScore == 0 {
		return ""
	}
	snippet := strings.Join(cLines[bestStart:bestStart+win], "\n")
	if len(snippet) > 220 {
		snippet = snippet[:220] + "…"
	}
	return fmt.Sprintf("closest match at lines %d-%d:\n%s", bestStart+1, bestStart+win, snippet)
}
