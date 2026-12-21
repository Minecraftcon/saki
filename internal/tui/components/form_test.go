package components

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// --- helpers ---------------------------------------------------------------

func formKeyEv(k tcell.Key) *tcell.EventKey {
	return tcell.NewEventKey(k, 0, tcell.ModNone)
}

func formTabs(n int) []tcell.EventKey {
	out := make([]tcell.EventKey, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, *tcell.NewEventKey(tcell.KeyTab, '\t', tcell.ModNone))
	}
	return out
}

func providerFormScreenText(s tcell.SimulationScreen) string {
	cells, w, h := s.GetContents()
	var text strings.Builder
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			runes := cells[y*w+x].Runes
			if len(runes) > 0 {
				text.WriteString(string(runes))
			} else {
				text.WriteByte(' ')
			}
		}
		text.WriteByte('\n')
	}
	return text.String()
}

// --- state machine: navigation ---------------------------------------------

func TestProviderFormNavigation(t *testing.T) {
	st := NewProviderFormState(ProviderFormValues{Kind: "openai"})
	if st.Focus != ProviderFieldName {
		t.Fatalf("initial focus = %d, want Name (%d)", st.Focus, ProviderFieldName)
	}
	steps := []struct {
		name string
		ev   *tcell.EventKey
		want int
	}{
		{"Tab Name->Kind", tcell.NewEventKey(tcell.KeyTab, '\t', tcell.ModNone), ProviderFieldKind},
		{"Tab Kind->BaseURL", tcell.NewEventKey(tcell.KeyTab, '\t', tcell.ModNone), ProviderFieldBaseURL},
		{"Shift+Tab (Backtab) BaseURL->Kind", formKeyEv(tcell.KeyBacktab), ProviderFieldKind},
		{"Shift+Tab (Tab+ModShift) Kind->Name", tcell.NewEventKey(tcell.KeyTab, '\t', tcell.ModShift), ProviderFieldName},
		{"Down Name->Kind", formKeyEv(tcell.KeyDown), ProviderFieldKind},
		{"Down Kind->BaseURL", formKeyEv(tcell.KeyDown), ProviderFieldBaseURL},
		{"Down BaseURL->APIKey", formKeyEv(tcell.KeyDown), ProviderFieldAPIKey},
		{"Down APIKey->Context", formKeyEv(tcell.KeyDown), ProviderFieldContextWindow},
		{"Down Context->Save", formKeyEv(tcell.KeyDown), ProviderFieldSave},
		{"Down Save->Cancel", formKeyEv(tcell.KeyDown), ProviderFieldCancel},
		{"Down Cancel wraps->Name", formKeyEv(tcell.KeyDown), ProviderFieldName},
		{"Up Name wraps->Cancel", formKeyEv(tcell.KeyUp), ProviderFieldCancel},
		{"Up Cancel->Save", formKeyEv(tcell.KeyUp), ProviderFieldSave},
		{"Tab Save->Cancel", tcell.NewEventKey(tcell.KeyTab, '\t', tcell.ModNone), ProviderFieldCancel},
	}
	for _, s := range steps {
		if done := st.HandleEvent(s.ev); done {
			t.Fatalf("%s: form finished unexpectedly", s.name)
		}
		if st.Focus != s.want {
			t.Errorf("%s: focus = %d, want %d", s.name, st.Focus, s.want)
		}
	}
}

// --- state machine: Kind toggle + text cursor ------------------------------

func TestProviderFormKindToggleAndTextCursor(t *testing.T) {
	st := NewProviderFormState(ProviderFormValues{})
	// Move to Kind and toggle both ways with Left/Right.
	st.HandleEvent(formKeyEv(tcell.KeyDown))
	if st.Focus != ProviderFieldKind {
		t.Fatalf("focus = %d, want Kind", st.Focus)
	}
	for _, tc := range []struct {
		key  tcell.Key
		want string
	}{
		{tcell.KeyRight, "anthropic"},
		{tcell.KeyRight, "openai"},
		{tcell.KeyLeft, "anthropic"},
		{tcell.KeyLeft, "openai"},
	} {
		st.HandleEvent(formKeyEv(tc.key))
		if st.Values.Kind != tc.want {
			t.Errorf("after %v: Kind = %q, want %q", tc.key, st.Values.Kind, tc.want)
		}
	}
	// Space also toggles the Kind selector.
	st.HandleEvent(tcell.NewEventKey(tcell.KeyRune, ' ', tcell.ModNone))
	if st.Values.Kind != "anthropic" {
		t.Errorf("after Space on Kind: Kind = %q, want anthropic", st.Values.Kind)
	}

	// In a text field Left/Right move the cursor (they must not toggle
	// Kind): type "ab", Left, insert "X" -> "aXb".
	st.Focus = ProviderFieldName
	st.cursors[ProviderFieldName] = 0
	for _, r := range "ab" {
		st.HandleEvent(tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	st.HandleEvent(formKeyEv(tcell.KeyLeft))
	st.HandleEvent(tcell.NewEventKey(tcell.KeyRune, 'X', tcell.ModNone))
	if st.Values.Name != "aXb" {
		t.Errorf("Name after cursor insert = %q, want aXb", st.Values.Name)
	}
	if st.Values.Kind != "anthropic" {
		t.Errorf("text-field Left/Right changed Kind to %q, want anthropic (unchanged)", st.Values.Kind)
	}
	// Backspace deletes before the cursor; Home/End jump.
	st.HandleEvent(formKeyEv(tcell.KeyBackspace2))
	if st.Values.Name != "ab" {
		t.Errorf("Name after Backspace = %q, want ab", st.Values.Name)
	}
	st.HandleEvent(formKeyEv(tcell.KeyHome))
	st.HandleEvent(tcell.NewEventKey(tcell.KeyRune, 'Z', tcell.ModNone))
	if st.Values.Name != "Zab" {
		t.Errorf("Name after Home+insert = %q, want Zab", st.Values.Name)
	}
	st.HandleEvent(formKeyEv(tcell.KeyEnd))
	st.HandleEvent(formKeyEv(tcell.KeyDelete)) // nothing after cursor: no-op
	if st.Values.Name != "Zab" {
		t.Errorf("Name after End+Delete = %q, want Zab", st.Values.Name)
	}
	// Left/Right on the buttons moves between Save and Cancel.
	st.Focus = ProviderFieldSave
	st.HandleEvent(formKeyEv(tcell.KeyRight))
	if st.Focus != ProviderFieldCancel {
		t.Errorf("Right on Save: focus = %d, want Cancel", st.Focus)
	}
	st.HandleEvent(formKeyEv(tcell.KeyLeft))
	if st.Focus != ProviderFieldSave {
		t.Errorf("Left on Cancel: focus = %d, want Save", st.Focus)
	}
}

// --- validation --------------------------------------------------------------

func TestValidateProviderForm(t *testing.T) {
	t.Setenv("SAKI_FORM_TEST_MISSING", "")
	t.Setenv("SAKI_FORM_TEST_SET", "secret")

	cases := []struct {
		name       string
		in         ProviderFormValues
		wantErrSub string // "" = valid
		wantTokens int
		wantKind   string
	}{
		{"empty name", ProviderFormValues{BaseURL: "https://x/v1", APIKey: "k"}, "Name is required", 0, ""},
		{"empty base URL", ProviderFormValues{Name: "P", APIKey: "k"}, "Base URL is required", 0, ""},
		{"unset env var key", ProviderFormValues{Name: "P", BaseURL: "https://x/v1", APIKey: "{SAKI_FORM_TEST_MISSING}"}, "env var SAKI_FORM_TEST_MISSING is not set", 0, ""},
		{"set env var key + 128K", ProviderFormValues{Name: "P", BaseURL: "https://x/v1", APIKey: "{SAKI_FORM_TEST_SET}", ContextWindow: "128K"}, "", 128000, "openai"},
		{"literal key, empty context defaults to 65K", ProviderFormValues{Name: "P", BaseURL: "https://x/v1", APIKey: "k"}, "", 65000, "openai"},
		{"1M context anthropic trimmed", ProviderFormValues{Name: " P ", Kind: " Anthropic ", BaseURL: " https://x/v1 ", APIKey: " k ", ContextWindow: " 1M "}, "", 1000000, "anthropic"},
		{"invalid context", ProviderFormValues{Name: "P", BaseURL: "https://x/v1", APIKey: "k", ContextWindow: "abc"}, "invalid context size", 0, ""},
		{"invalid kind", ProviderFormValues{Name: "P", Kind: "bogus", BaseURL: "https://x/v1", APIKey: "k"}, "Kind must be openai or anthropic", 0, ""},
	}
	for _, tc := range cases {
		out, errStr := ValidateProviderForm(tc.in)
		if tc.wantErrSub == "" {
			if errStr != "" {
				t.Errorf("%s: err = %q, want valid", tc.name, errStr)
				continue
			}
			if out.ContextTokens != tc.wantTokens {
				t.Errorf("%s: ContextTokens = %d, want %d", tc.name, out.ContextTokens, tc.wantTokens)
			}
			if out.Kind != tc.wantKind {
				t.Errorf("%s: Kind = %q, want %q", tc.name, out.Kind, tc.wantKind)
			}
		} else {
			if !strings.Contains(errStr, tc.wantErrSub) {
				t.Errorf("%s: err = %q, want substring %q", tc.name, errStr, tc.wantErrSub)
			}
			if out.ContextTokens != 0 {
				t.Errorf("%s: ContextTokens = %d on failure, want 0", tc.name, out.ContextTokens)
			}
		}
	}
	// The valid case also trims the surrounding whitespace.
	out, errStr := ValidateProviderForm(ProviderFormValues{Name: " P ", Kind: " Anthropic ", BaseURL: " https://x/v1 ", APIKey: " k ", ContextWindow: " 1M "})
	if errStr != "" || out.Name != "P" || out.BaseURL != "https://x/v1" || out.APIKey != "k" || out.ContextWindow != "1M" {
		t.Errorf("trimmed valid form = %+v err=%q", out, errStr)
	}
}

// Save with an unset {ENV_VAR} keeps the form open, shows the error and
// focuses the API-key field; fixing the key and saving again submits.
func TestProviderFormSaveValidationFocusAndSubmit(t *testing.T) {
	t.Setenv("SAKI_FORM_TEST_MISSING", "")
	st := NewProviderFormState(ProviderFormValues{
		Name: "P", Kind: "openai", BaseURL: "https://x/v1", APIKey: "{SAKI_FORM_TEST_MISSING}",
	})
	st.Focus = ProviderFieldSave
	if done := st.HandleEvent(formKeyEv(tcell.KeyEnter)); done {
		t.Fatal("Enter on Save finished the form despite unset env var")
	}
	if !strings.Contains(st.Err, "env var SAKI_FORM_TEST_MISSING is not set") {
		t.Fatalf("Err = %q, want unset-env error", st.Err)
	}
	if st.Focus != ProviderFieldAPIKey {
		t.Fatalf("focus after failed save = %d, want APIKey (%d)", st.Focus, ProviderFieldAPIKey)
	}
	if st.Submitted() || st.Done() {
		t.Fatal("form marked done/submitted after failed validation")
	}

	st.Values.APIKey = "literal-key"
	st.Focus = ProviderFieldSave
	if done := st.HandleEvent(formKeyEv(tcell.KeyEnter)); !done {
		t.Fatal("Enter on Save did not finish the form after fixing the key")
	}
	if !st.Submitted() {
		t.Fatal("Submitted() = false after successful save")
	}
	if st.Values.ContextTokens != 65000 {
		t.Errorf("ContextTokens = %d, want default 65000 for empty context", st.Values.ContextTokens)
	}
	if st.Err != "" {
		t.Errorf("Err = %q after successful save, want empty", st.Err)
	}
}

// Tapping the Kind row toggles it; tapping Save submits.
func TestProviderFormMouseClicks(t *testing.T) {
	st := NewProviderFormState(ProviderFormValues{Name: "P", BaseURL: "https://x/v1", APIKey: "k"})
	// Tap the Kind row: focus + toggle.
	st.HandleEvent(tcell.NewEventMouse(20, providerFormKindY, tcell.Button1, tcell.ModNone))
	if st.Focus != ProviderFieldKind || st.Values.Kind != "anthropic" {
		t.Fatalf("after Kind tap: focus=%d kind=%q, want Kind/anthropic", st.Focus, st.Values.Kind)
	}
	// Tap the Name row: focus only, no kind change.
	st.HandleEvent(tcell.NewEventMouse(20, providerFormNameY, tcell.Button1, tcell.ModNone))
	if st.Focus != ProviderFieldName || st.Values.Kind != "anthropic" {
		t.Fatalf("after Name tap: focus=%d kind=%q, want Name/anthropic", st.Focus, st.Values.Kind)
	}
	// Tap Save (inside its span on the buttons row): submits.
	sx0, sx1, _, _, sy, _ := providerFormButtonSpans(false)
	if done := st.HandleEvent(tcell.NewEventMouse(sx0+1, sy, tcell.Button1, tcell.ModNone)); !done || !st.Submitted() {
		t.Fatalf("tap Save: done=%v submitted=%v (span %d-%d), want submitted", done, st.Submitted(), sx0, sx1)
	}
}

// Esc and the Cancel button both finish the form unsubmitted.
func TestProviderFormStateCancel(t *testing.T) {
	st := NewProviderFormState(ProviderFormValues{Name: "P"})
	if done := st.HandleEvent(formKeyEv(tcell.KeyEscape)); !done || st.Submitted() {
		t.Fatalf("Esc: done=%v submitted=%v, want done=true submitted=false", done, st.Submitted())
	}
	st = NewProviderFormState(ProviderFormValues{Name: "P"})
	st.Focus = ProviderFieldCancel
	if done := st.HandleEvent(formKeyEv(tcell.KeyEnter)); !done || st.Submitted() {
		t.Fatalf("Enter on Cancel: done=%v submitted=%v, want done=true submitted=false", done, st.Submitted())
	}
}

// A preset ContextTokens (editing) is shown as its exact size text.
func TestProviderFormPrefillsContextTokens(t *testing.T) {
	st := NewProviderFormState(ProviderFormValues{Name: "P", ContextTokens: 128000})
	if st.Values.ContextWindow != "128K" {
		t.Errorf("ContextWindow = %q, want 128K", st.Values.ContextWindow)
	}
	st = NewProviderFormState(ProviderFormValues{Name: "P", ContextTokens: 131072})
	if st.Values.ContextWindow != "131072" {
		t.Errorf("ContextWindow = %q, want 131072 (exact round-trip)", st.Values.ContextWindow)
	}
	// The prefilled text parses back to the exact preset token count.
	st.Values.BaseURL = "https://x/v1"
	if out, errStr := ValidateProviderForm(st.Values); errStr != "" || out.ContextTokens != 131072 {
		t.Errorf("Validate(prefilled 131072) = tokens %d err %q, want 131072/ok", out.ContextTokens, errStr)
	}
}

// --- screen-level: full form drives -----------------------------------------

func runProviderFormScreen(t *testing.T, events []tcell.EventKey) (ProviderFormValues, bool, tcell.SimulationScreen) {
	t.Helper()
	s := simScreen(t)
	s.SetSize(80, 24)
	SetOverlayEventSource(keyEvents(events...))
	vals, ok := TcellProviderForm(s, ProviderFormValues{Kind: "openai"})
	return vals, ok, s
}

func TestTcellProviderFormScreenSave(t *testing.T) {
	t.Setenv("SAKI_FORM_SCREEN_KEY", "secret")
	evs := append(runeKeys("MyProv"), formTabs(1)...) // Name -> Kind
	evs = append(evs, *formKeyEv(tcell.KeyRight))     // Kind -> anthropic
	evs = append(evs, formTabs(1)...)                 // -> Base URL
	evs = append(evs, runeKeys("https://example.invalid/v1")...)
	evs = append(evs, formTabs(1)...) // -> API Key
	evs = append(evs, runeKeys("{SAKI_FORM_SCREEN_KEY}")...)
	evs = append(evs, formTabs(1)...) // -> Context Window
	evs = append(evs, runeKeys("128K")...)
	evs = append(evs, formTabs(1)...) // -> Save
	evs = append(evs, *formKeyEv(tcell.KeyEnter))

	vals, ok, _ := runProviderFormScreen(t, evs)
	if !ok {
		t.Fatal("form returned ok=false, want submitted")
	}
	want := ProviderFormValues{
		Name: "MyProv", Kind: "anthropic", BaseURL: "https://example.invalid/v1",
		APIKey: "{SAKI_FORM_SCREEN_KEY}", ContextWindow: "128K", ContextTokens: 128000,
	}
	if vals != want {
		t.Fatalf("submitted values = %+v, want %+v", vals, want)
	}
}

func TestTcellProviderFormScreenCancelEsc(t *testing.T) {
	evs := append(runeKeys("Nope"), *formKeyEv(tcell.KeyEscape))
	if _, ok, _ := runProviderFormScreen(t, evs); ok {
		t.Fatal("Esc returned ok=true, want cancelled")
	}
}

func TestTcellProviderFormScreenCancelButton(t *testing.T) {
	evs := append(formTabs(6), *formKeyEv(tcell.KeyEnter)) // Name -> ... -> Cancel, Enter
	if _, ok, _ := runProviderFormScreen(t, evs); ok {
		t.Fatal("Enter on Cancel returned ok=true, want cancelled")
	}
}

// A failed save stays on the form with the error rendered inline.
func TestTcellProviderFormScreenFailedSaveInlineError(t *testing.T) {
	evs := append(formTabs(5), *formKeyEv(tcell.KeyEnter)) // -> Save, Enter (empty form)
	evs = append(evs, *formKeyEv(tcell.KeyEscape))         // then cancel out
	_, ok, s := runProviderFormScreen(t, evs)
	if ok {
		t.Fatal("ok = true, want cancelled after failed save + Esc")
	}
	text := providerFormScreenText(s)
	for _, want := range []string{"Name is required", "[ Save & Fetch Models ]", "[ Cancel ]", "Context Window", "Base URL", "API Key"} {
		if !strings.Contains(text, want) {
			t.Errorf("form screen missing %q:\n%s", want, text)
		}
	}
}

// While the API key holds an unset {ENV_VAR}, the warning shows next to
// the field even before Save is pressed.
func TestTcellProviderFormScreenUnsetEnvWarning(t *testing.T) {
	t.Setenv("SAKI_FORM_TEST_MISSING", "")
	evs := append(formTabs(3), runeKeys("{SAKI_FORM_TEST_MISSING}")...) // -> API Key, type
	evs = append(evs, *formKeyEv(tcell.KeyEscape))
	_, ok, s := runProviderFormScreen(t, evs)
	if ok {
		t.Fatal("ok = true, want cancelled")
	}
	if text := providerFormScreenText(s); !strings.Contains(text, "warning: env var SAKI_FORM_TEST_MISSING is not set") {
		t.Fatalf("form screen missing unset-env warning:\n%s", text)
	}
}

// Resize events Sync and redraw without losing typed input.
func TestTcellProviderFormScreenResize(t *testing.T) {
	s := simScreen(t)
	s.SetSize(80, 24)
	events := []tcell.Event{
		tcell.NewEventKey(tcell.KeyRune, 'A', tcell.ModNone),
		tcell.NewEventResize(80, 24),
		tcell.NewEventKey(tcell.KeyRune, 'B', tcell.ModNone),
		tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone),
	}
	i := 0
	SetOverlayEventSource(func() tcell.Event {
		if i >= len(events) {
			return tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)
		}
		ev := events[i]
		i++
		return ev
	})
	if _, ok := TcellProviderForm(s, ProviderFormValues{Kind: "openai"}); ok {
		t.Fatal("ok = true, want cancelled")
	}
	if text := providerFormScreenText(s); !strings.Contains(text, "AB") {
		t.Fatalf("typed text lost across resize:\n%s", text)
	}
}

// On narrow terminals the two buttons stack instead of being clipped.
func TestTcellProviderFormNarrowButtonsStack(t *testing.T) {
	s := simScreen(t)
	s.SetSize(40, 20)
	SetOverlayEventSource(keyEvents(*formKeyEv(tcell.KeyEscape)))
	if _, ok := TcellProviderForm(s, ProviderFormValues{Kind: "openai"}); ok {
		t.Fatal("ok = true, want cancelled")
	}
	text := providerFormScreenText(s)
	if !strings.Contains(text, providerSaveButtonText) || !strings.Contains(text, providerCancelButton) {
		t.Fatalf("narrow form clipped a button:\n%s", text)
	}
}

// The focused field label uses the active overlay theme's accent color.
func TestTcellProviderFormUsesOverlayTheme(t *testing.T) {
	s := simScreen(t)
	s.SetSize(80, 24)
	SetOverlayTheme(ThemeByName("nord"))
	SetOverlayEventSource(keyEvents(*formKeyEv(tcell.KeyEscape)))
	if _, ok := TcellProviderForm(s, ProviderFormValues{Kind: "openai"}); ok {
		t.Fatal("ok = true, want cancelled")
	}
	cells, w, _ := s.GetContents()
	// Name label is on the providerFormNameY row; the focused label is
	// rendered in nord's accent (136,192,208).
	want := tcell.NewRGBColor(136, 192, 208)
	var found bool
	for x := 0; x < w; x++ {
		c := cells[providerFormNameY*w+x]
		if len(c.Runes) == 1 && c.Runes[0] == 'N' {
			fg, _, _ := c.Style.Decompose()
			if fg != want {
				t.Fatalf("focused Name label fg = %v, want nord accent %v", fg, want)
			}
			found = true
			break
		}
	}
	if !found {
		t.Fatal("Name label not found in simulated screen")
	}
}
