package components

import "testing"

func TestRenderLaTeX(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`$\hbar \omega_c (n + 1/2)$`, `ħ ω_c (n + 1/2)`},
		{`$\dfrac{\hbar k_y}{m \omega_c}$`, `(ħ k_y)/(m ω_c)`},
		{`$E^2 + p_0^2$`, `E² + p₀²`},
		{`$\pm 1$`, `± 1`},
		{`keep ` + "`$HOME`" + ` untouched`, `keep ` + "`$HOME`" + ` untouched`},
		{`price is $5 and $10`, `price is $5 and $10`},
	}
	for _, tc := range cases {
		if got := RenderLaTeX(tc.in); got != tc.want {
			t.Errorf("RenderLaTeX(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
