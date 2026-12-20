package components

import (
	"regexp"
	"strings"
)

var (
	reDisplayMath = regexp.MustCompile(`(?s)\$\$(.+?)\$\$`)
	reInlineMath  = regexp.MustCompile(`\$([^\$\n]+?)\$`)
	reLatexCmd    = regexp.MustCompile(`\\([a-zA-Z]+)`)
)

var latexSymbols = map[string]string{
	// Greek lowercase
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ε",
	"varepsilon": "ε", "zeta": "ζ", "eta": "η", "theta": "θ", "vartheta": "ϑ",
	"iota": "ι", "kappa": "κ", "lambda": "λ", "mu": "μ", "nu": "ν",
	"xi": "ξ", "pi": "π", "varpi": "ϖ", "rho": "ρ", "varrho": "ϱ",
	"sigma": "σ", "varsigma": "ς", "tau": "τ", "upsilon": "υ", "phi": "φ",
	"varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
	// Greek uppercase
	"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ", "Xi": "Ξ",
	"Pi": "Π", "Sigma": "Σ", "Upsilon": "Υ", "Phi": "Φ", "Psi": "Ψ", "Omega": "Ω",
	// Physics & math symbols
	"hbar": "ħ", "hslash": "ħ", "ell": "ℓ", "infty": "∞", "partial": "∂",
	"nabla": "∇", "pm": "±", "mp": "∓", "times": "×", "cdot": "·", "div": "÷",
	"approx": "≈", "neq": "≠", "ne": "≠", "leq": "≤", "le": "≤", "geq": "≥", "ge": "≥",
	"equiv": "≡", "sim": "∼", "simeq": "≃", "propto": "∝", "ll": "≪", "gg": "≫",
	"to": "→", "rightarrow": "→", "leftarrow": "←", "leftrightarrow": "↔",
	"Rightarrow": "⇒", "Leftarrow": "⇐", "Leftrightarrow": "⇔", "mapsto": "↦",
	"in": "∈", "notin": "∉", "subset": "⊂", "subseteq": "⊆", "supset": "⊃",
	"cup": "∪", "cap": "∩", "emptyset": "∅", "forall": "∀", "exists": "∃",
	"langle": "⟨", "rangle": "⟩", "int": "∫", "iint": "∬", "oint": "∮",
	"sum": "∑", "prod": "∏", "circ": "°", "degree": "°", "perp": "⊥",
	"parallel": "∥", "angle": "∠", "star": "⋆", "dagger": "†", "otimes": "⊗",
	"oplus": "⊕", "therefore": "∴", "because": "∵",
	// Spacing/layout no-ops
	"left": "", "right": "", "big": "", "Big": "", "bigg": "", "Bigg": "",
	"quad": " ", "qquad": "  ", "displaystyle": "",
}

var superMap = map[rune]rune{
	'0': '⁰', '1': '¹', '2': '²', '3': '³', '4': '⁴',
	'5': '⁵', '6': '⁶', '7': '⁷', '8': '⁸', '9': '⁹',
	'+': '⁺', '-': '⁻', '=': '⁼', '(': '⁽', ')': '⁾',
	'n': 'ⁿ', 'i': 'ⁱ',
}

var subMap = map[rune]rune{
	'0': '₀', '1': '₁', '2': '₂', '3': '₃', '4': '₄',
	'5': '₅', '6': '₆', '7': '₇', '8': '₈', '9': '₉',
	'+': '₊', '-': '₋', '=': '₌', '(': '₍', ')': '₎',
	'a': 'ₐ', 'e': 'ₑ', 'h': 'ₕ', 'i': 'ᵢ', 'j': 'ⱼ',
	'k': 'ₖ', 'l': 'ₗ', 'm': 'ₘ', 'n': 'ₙ', 'o': 'ₒ',
	'p': 'ₚ', 'r': 'ᵣ', 's': 'ₛ', 't': 'ₜ', 'u': 'ᵤ',
	'v': 'ᵥ', 'x': 'ₓ',
}

// RenderLaTeX converts common inline ($...$) and display ($$...$$) LaTeX math
// into Unicode text while leaving fenced and inline code untouched.
func RenderLaTeX(input string) string {
	if !strings.ContainsRune(input, '$') {
		return input
	}
	var out strings.Builder
	lines := strings.Split(input, "\n")
	inFence := false
	for i, line := range lines {
		if i > 0 {
			out.WriteByte('\n')
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			out.WriteString(line)
			continue
		}
		if inFence {
			out.WriteString(line)
			continue
		}
		out.WriteString(renderLaTeXOutsideCode(line))
	}
	return out.String()
}

func renderLaTeXOutsideCode(line string) string {
	// Split on backticks so inline code spans ($HOME, awk `$1`) stay untouched.
	parts := strings.Split(line, "`")
	for i := 0; i < len(parts); i += 2 {
		s := reDisplayMath.ReplaceAllStringFunc(parts[i], func(m string) string {
			inner := m[2 : len(m)-2]
			return latexExprToUnicode(inner)
		})
		s = reInlineMath.ReplaceAllStringFunc(s, func(m string) string {
			inner := m[1 : len(m)-1]
			// Avoid turning "$5 and $10" into math.
			if strings.HasPrefix(inner, " ") || strings.HasSuffix(inner, " ") {
				return m
			}
			return latexExprToUnicode(inner)
		})
		parts[i] = s
	}
	return strings.Join(parts, "`")
}

func latexExprToUnicode(s string) string {
	s = strings.TrimSpace(s)
	// LaTeX spacing escapes
	s = strings.ReplaceAll(s, `\,`, " ")
	s = strings.ReplaceAll(s, `\;`, " ")
	s = strings.ReplaceAll(s, `\!`, "")
	s = strings.ReplaceAll(s, `\:`, " ")

	// \frac{a}{b} / \dfrac{a}{b} / \tfrac{a}{b}
	for _, cmd := range []string{`\dfrac`, `\tfrac`, `\frac`} {
		s = replaceTwoArgCmd(s, cmd, func(a, b string) string {
			a = latexExprToUnicode(a)
			b = latexExprToUnicode(b)
			if len([]rune(a)) > 2 && !isWrapped(a) {
				a = "(" + a + ")"
			}
			if len([]rune(b)) > 2 && !isWrapped(b) {
				b = "(" + b + ")"
			}
			return a + "/" + b
		})
	}
	// \sqrt{x}
	s = replaceOneArgCmd(s, `\sqrt`, func(a string) string {
		a = latexExprToUnicode(a)
		if len([]rune(a)) > 1 {
			return "√(" + a + ")"
		}
		return "√" + a
	})
	// Combining accents
	s = replaceOneArgCmd(s, `\hat`, func(a string) string {
		a = latexExprToUnicode(a)
		if len([]rune(a)) == 1 {
			return a + "\u0302"
		}
		return a
	})
	s = replaceOneArgCmd(s, `\bar`, func(a string) string {
		a = latexExprToUnicode(a)
		if len([]rune(a)) == 1 {
			return a + "\u0304"
		}
		return a
	})
	s = replaceOneArgCmd(s, `\vec`, func(a string) string {
		a = latexExprToUnicode(a)
		if len([]rune(a)) == 1 {
			return a + "\u20d7"
		}
		return a
	})
	// Unwrap font/text commands
	for _, cmd := range []string{`\mathbf`, `\mathrm`, `\mathit`, `\mathcal`, `\mathbb`, `\text`, `\operatorname`} {
		s = replaceOneArgCmd(s, cmd, latexExprToUnicode)
	}

	// Replace known \command symbols
	s = reLatexCmd.ReplaceAllStringFunc(s, func(m string) string {
		if sym, ok := latexSymbols[m[1:]]; ok {
			return sym
		}
		return m
	})

	// Convert ^{...} / ^x and _{...} / _x
	s = replaceScripts(s, '^', superMap)
	s = replaceScripts(s, '_', subMap)

	return s
}

func isWrapped(s string) bool {
	return len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')'
}

func readBraceArg(s string, start int) (content string, end int, ok bool) {
	if start >= len(s) || s[start] != '{' {
		return "", start, false
	}
	depth := 0
	for i := start; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start+1 : i], i + 1, true
			}
		}
	}
	return "", start, false
}

func replaceOneArgCmd(s, cmd string, fn func(string) string) string {
	for {
		idx := strings.Index(s, cmd)
		if idx < 0 {
			return s
		}
		after := idx + len(cmd)
		if after < len(s) && s[after] >= 'a' && s[after] <= 'z' {
			// Avoid matching a prefix of a longer command.
			return s[:after] + replaceOneArgCmd(s[after:], cmd, fn)
		}
		arg, end, ok := readBraceArg(s, after)
		if !ok {
			return s
		}
		s = s[:idx] + fn(arg) + s[end:]
	}
}

func replaceTwoArgCmd(s, cmd string, fn func(string, string) string) string {
	for {
		idx := strings.Index(s, cmd)
		if idx < 0 {
			return s
		}
		after := idx + len(cmd)
		a, endA, okA := readBraceArg(s, after)
		if !okA {
			return s
		}
		b, endB, okB := readBraceArg(s, endA)
		if !okB {
			return s
		}
		s = s[:idx] + fn(a, b) + s[endB:]
	}
}

func replaceScripts(s string, marker byte, table map[rune]rune) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != marker || i+1 >= len(s) {
			sb.WriteByte(s[i])
			continue
		}
		var raw string
		end := i + 1
		if s[i+1] == '{' {
			content, e, ok := readBraceArg(s, i+1)
			if !ok {
				sb.WriteByte(s[i])
				continue
			}
			raw = content
			end = e - 1
		} else {
			raw = string(s[i+1])
		}
		mapped, ok := mapRunes(raw, table)
		if ok {
			sb.WriteString(mapped)
		} else {
			sb.WriteByte(marker)
			if len([]rune(raw)) > 1 {
				sb.WriteString("(" + raw + ")")
			} else {
				sb.WriteString(raw)
			}
		}
		i = end
	}
	return sb.String()
}

func mapRunes(s string, table map[rune]rune) (string, bool) {
	var sb strings.Builder
	for _, r := range s {
		m, ok := table[r]
		if !ok {
			return "", false
		}
		sb.WriteRune(m)
	}
	return sb.String(), true
}
