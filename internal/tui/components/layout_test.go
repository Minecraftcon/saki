package components

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

// --- ScreenLayout breakpoints ----------------------------------------------

func TestComputeScreenLayoutBreakpoints(t *testing.T) {
	cases := []struct {
		name                       string
		w, h                       int
		compact, tiny, short       bool
		padding, inner             int
		stacked                    bool
		labelLayout                LabelLayoutMode
		visibleRows3, visibleRows2 int
	}{
		{"desktop 80x24", 80, 24, false, false, false, 2, 76, false, LabelSideBySide, 21, 22},
		{"compact 50x24", 50, 24, true, false, false, 1, 48, true, LabelStacked, 21, 22},
		{"compact 48x24 (Termux landscape)", 48, 24, true, false, false, 1, 46, true, LabelStacked, 21, 22},
		{"tiny 36x18 (Termux portrait)", 36, 18, true, true, false, 0, 36, true, LabelStacked, 15, 16},
		{"short 80x12", 80, 12, false, false, true, 2, 76, false, LabelSideBySide, 9, 10},
		{"tiny+short 36x12", 36, 12, true, true, true, 0, 36, true, LabelStacked, 9, 10},
		{"boundary 60x18", 60, 18, false, false, false, 2, 56, false, LabelSideBySide, 15, 16},
		{"boundary 59 wide", 59, 20, true, false, false, 1, 57, true, LabelStacked, 17, 18},
		{"boundary 44 not tiny", 44, 20, true, false, false, 1, 42, true, LabelStacked, 17, 18},
		{"boundary 43 tiny", 43, 20, true, true, false, 0, 43, true, LabelStacked, 17, 18},
		{"boundary 17 short", 80, 17, false, false, true, 2, 76, false, LabelSideBySide, 14, 15},
	}
	for _, tc := range cases {
		l := ComputeScreenLayout(tc.w, tc.h)
		if l.Width != tc.w || l.Height != tc.h {
			t.Errorf("%s: size = %dx%d, want %dx%d", tc.name, l.Width, l.Height, tc.w, tc.h)
		}
		if l.Compact != tc.compact || l.Tiny != tc.tiny || l.Short != tc.short {
			t.Errorf("%s: flags compact=%v tiny=%v short=%v, want %v/%v/%v",
				tc.name, l.Compact, l.Tiny, l.Short, tc.compact, tc.tiny, tc.short)
		}
		if l.Padding() != tc.padding || l.InnerWidth() != tc.inner || l.SafeWidth() != tc.inner {
			t.Errorf("%s: padding/inner = %d/%d (safe %d), want %d/%d", tc.name, l.Padding(), l.InnerWidth(), l.SafeWidth(), tc.padding, tc.inner)
		}
		if l.StackedLabels() != tc.stacked || l.SideBySideLabels() == tc.stacked || l.LabelLayout() != tc.labelLayout {
			t.Errorf("%s: stacked=%v layout=%v, want stacked=%v/%v", tc.name, l.StackedLabels(), l.LabelLayout(), tc.stacked, tc.labelLayout)
		}
		if got := l.VisibleRows(3); got != tc.visibleRows3 {
			t.Errorf("%s: VisibleRows(3) = %d, want %d", tc.name, got, tc.visibleRows3)
		}
		if got := l.VisibleRows(2); got != tc.visibleRows2 {
			t.Errorf("%s: VisibleRows(2) = %d, want %d", tc.name, got, tc.visibleRows2)
		}
		if got := l.PickerRows(); got != tc.visibleRows3 {
			t.Errorf("%s: PickerRows() = %d, want %d", tc.name, got, tc.visibleRows3)
		}
	}
}

func TestScreenLayoutDegenerateSizes(t *testing.T) {
	l := ComputeScreenLayout(-5, -1)
	if l.Width != 0 || l.Height != 0 {
		t.Fatalf("negative size clamped to %dx%d, want 0x0", l.Width, l.Height)
	}
	if l.InnerWidth() != 0 || l.VisibleRows(3) != 0 {
		t.Errorf("zero layout inner/visible = %d/%d, want 0/0", l.InnerWidth(), l.VisibleRows(3))
	}
	// A screen with any height always offers at least one row.
	if got := ComputeScreenLayout(20, 2).VisibleRows(3); got != 1 {
		t.Errorf("VisibleRows(3) on 20x2 = %d, want 1", got)
	}
	// Width-only layouts (quick menus) know no height: not Short.
	w := LayoutForWidth(36)
	if !w.Tiny || !w.Compact || w.Short || w.Height != 0 {
		t.Errorf("LayoutForWidth(36) = %+v, want Tiny+Compact, no height, not Short", w)
	}
	if w.VisibleRows(2) != 0 || w.InnerWidth() != 36 {
		t.Errorf("LayoutForWidth(36) visible/inner = %d/%d, want 0/36", w.VisibleRows(2), w.InnerWidth())
	}
	if got := NewScreenLayout(50, 24); got != ComputeScreenLayout(50, 24) {
		t.Errorf("NewScreenLayout(50,24) = %+v, want same as ComputeScreenLayout", got)
	}
}

func TestClampLineAndFit(t *testing.T) {
	// Exact fits are preserved untouched (no spurious ellipsis).
	if got := ClampLine("12345", 5); got != "12345" {
		t.Errorf("exact fit = %q, want unchanged", got)
	}
	if got := ClampLine("123456", 5); got != "1234…" || visibleLen(got) != 5 {
		t.Errorf("overflow = %q (visible %d), want %q (5)", got, visibleLen(got), "1234…")
	}
	if got := ClampLine("abc", 0); got != "" {
		t.Errorf("max 0 = %q, want empty", got)
	}
	// ANSI sequences neither count nor get sliced.
	styled := "\x1b[31mabcdef\x1b[0m"
	if got := ClampLine(styled, 6); got != styled {
		t.Errorf("styled exact fit changed: %q", got)
	}
	got := ClampLine(styled, 4)
	if visibleLen(got) != 4 || !strings.HasSuffix(stripANSI(got), "…") || strings.Contains(got, "\x1b[31mab") == false {
		t.Errorf("styled clamp = %q (visible %d), want 4 cells ending in ellipsis", got, visibleLen(got))
	}
	// Layout.Fit clamps to the safe inner width.
	l := ComputeScreenLayout(36, 18)
	if got := l.Fit("0123456789012345678901234567890123456789"); visibleLen(got) != 36 {
		t.Errorf("Fit on tiny = %q (visible %d), want 36 cells", got, visibleLen(got))
	}
	if got := ComputeScreenLayout(0, 0).Fit("abc"); got != "" {
		t.Errorf("Fit on zero layout = %q, want empty (no inner width)", got)
	}
}

func TestScrollToVisibleHelper(t *testing.T) {
	cases := []struct {
		name                        string
		focus, total, viewport, cur int
		want                        int
	}{
		{"focus inside keeps offset", 5, 14, 10, 3, 3}, // rows 3..12 visible
		{"focus below scrolls just enough", 12, 14, 10, 0, 3},
		{"focus above scrolls up to it", 1, 14, 10, 3, 1},
		{"body fits: always 0", 12, 8, 10, 4, 0},
		{"clamped to last page", 13, 14, 10, 99, 4},
		{"negative clamped", 0, 14, 10, -2, 0},
		{"no viewport", 5, 14, 0, 3, 0},
	}
	for _, tc := range cases {
		if got := ScrollToVisible(tc.focus, tc.total, tc.viewport, tc.cur); got != tc.want {
			t.Errorf("%s: ScrollToVisible(%d,%d,%d,%d) = %d, want %d", tc.name, tc.focus, tc.total, tc.viewport, tc.cur, got, tc.want)
		}
	}
	// The layout method derives the viewport from the height.
	l := ComputeScreenLayout(36, 12) // VisibleRows(2) = 10
	if got := l.ScrollToVisible(12, 14, 0, 2); got != 3 {
		t.Errorf("layout ScrollToVisible = %d, want 3", got)
	}
}

// --- Provider form on mobile sizes ------------------------------------------

func screenLines(t *testing.T, s tcell.SimulationScreen) []string {
	t.Helper()
	return strings.Split(providerFormScreenText(s), "\n")
}

func findScreenLine(lines []string, sub string) int {
	for i, ln := range lines {
		if strings.Contains(ln, sub) {
			return i
		}
	}
	return -1
}

// At 50x24 (Compact) labels stack above inputs, and a value too
// long for the desktop label column fits in the full-width input.
func TestProviderFormCompactStacksLabels(t *testing.T) {
	s := simScreen(t)
	s.SetSize(50, 24)
	longURL := "https://example.invalid/some/long/path/v1" // 42 cells: > 50-19, < 50-3
	st := NewProviderFormState(ProviderFormValues{Name: "MyProv", Kind: "openai", BaseURL: longURL, APIKey: "k"})
	st.draw(s, "Add provider")
	if !st.rows.stacked {
		t.Fatal("50-wide form did not record stacked layout")
	}
	lines := screenLines(t, s)
	nameRow := findScreenLine(lines, "Name:")
	if nameRow < 0 {
		t.Fatalf("Name label not drawn:\n%s", strings.Join(lines, "\n"))
	}
	if strings.Contains(lines[nameRow], "MyProv") {
		t.Errorf("Name value shares the label row on compact (want stacked):\n%s", lines[nameRow])
	}
	if nameRow+1 >= len(lines) || !strings.Contains(lines[nameRow+1], "MyProv") {
		t.Errorf("Name input row below label missing MyProv:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(providerFormScreenText(s), longURL) {
		t.Errorf("full-width stacked input clipped the long URL:\n%s", providerFormScreenText(s))
	}
}

// At desktop width the same values stay side-by-side on one row.
func TestProviderFormDesktopStaysSideBySide(t *testing.T) {
	s := simScreen(t)
	s.SetSize(80, 24)
	st := NewProviderFormState(ProviderFormValues{Name: "MyProv", Kind: "openai", BaseURL: "https://x/v1", APIKey: "k"})
	st.draw(s, "Add provider")
	if st.rows.stacked {
		t.Fatal("80-wide form recorded stacked layout")
	}
	lines := screenLines(t, s)
	nameRow := findScreenLine(lines, "Name:")
	if nameRow != providerFormNameY {
		t.Fatalf("desktop Name row = %d, want legacy row %d:\n%s", nameRow, providerFormNameY, strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[nameRow], "MyProv") {
		t.Errorf("desktop Name value not beside its label:\n%s", lines[nameRow])
	}
}

func TestProviderFormButtonLabelsByWidth(t *testing.T) {
	cases := []struct {
		w            int
		save, cancel string
		stacked      bool
	}{
		{80, providerSaveButtonText, providerCancelButton, false},
		{50, providerSaveButtonText, providerCancelButton, false}, // full labels fit side by side (42 cells)
		{40, providerSaveButtonText, providerCancelButton, true},  // full labels stacked, as before
		{36, providerSaveButtonText, providerCancelButton, true},  // Termux portrait: still fits stacked
		{25, providerSaveButtonText, providerCancelButton, true},  // full label is 23 cells: fits stacked at 25
		{24, providerSaveButtonShort, providerCancelButton, true},
		{20, providerSaveButtonShort, providerCancelButton, true},
		{8, providerSaveButtonTiny, "[Cancel]", true},
	}
	for _, tc := range cases {
		layout := ComputeScreenLayout(tc.w, 24)
		save, cancel, stacked := providerFormButtonLabels(layout)
		if save != tc.save || cancel != tc.cancel || stacked != tc.stacked {
			t.Errorf("width %d: buttons = (%q,%q,stacked=%v), want (%q,%q,%v)", tc.w, save, cancel, stacked, tc.save, tc.cancel, tc.stacked)
		}
		// The chosen arrangement must fit the width: margin + marker + label(s).
		margin := 1
		if layout.Tiny {
			margin = 0
		}
		need := margin + 2 + visibleLen(save)
		if !stacked {
			need += 3 + 2 + visibleLen(cancel)
		}
		if need > tc.w {
			t.Errorf("width %d: buttons need %d cells, overflow", tc.w, need)
		}
	}
}

// At 36x18 both (full) buttons are drawn stacked and visible.
func TestProviderFormTinyButtonsVisible(t *testing.T) {
	s := simScreen(t)
	s.SetSize(36, 18)
	SetOverlayEventSource(keyEvents(*formKeyEv(tcell.KeyEscape)))
	if _, ok := TcellProviderForm(s, ProviderFormValues{Kind: "openai"}); ok {
		t.Fatal("ok = true, want cancelled")
	}
	text := providerFormScreenText(s)
	for _, want := range []string{providerSaveButtonText, providerCancelButton, "Name:", "Base URL:", "Context Window:"} {
		if !strings.Contains(text, want) {
			t.Errorf("tiny form missing %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "Tab move") {
		t.Errorf("tiny form hint was not shortened:\n%s", text)
	}
}

// On a short terminal (36x12) tabbing to Save scrolls the body so
// the focused button stays in the viewport.
func TestProviderFormShortScrollsToFocusedButton(t *testing.T) {
	s := simScreen(t)
	s.SetSize(36, 12)
	evs := append(formTabs(5), *formKeyEv(tcell.KeyEscape)) // Name -> ... -> Save, then cancel
	SetOverlayEventSource(keyEvents(evs...))
	if _, ok := TcellProviderForm(s, ProviderFormValues{Kind: "openai"}); ok {
		t.Fatal("ok = true, want cancelled")
	}
	text := providerFormScreenText(s)
	if !strings.Contains(text, providerSaveButtonText) {
		t.Fatalf("focused Save button scrolled out of the 36x12 viewport:\n%s", text)
	}
	if !strings.Contains(text, "Context Window:") {
		t.Errorf("Context field should be visible above Save:\n%s", text)
	}
	if strings.Contains(text, "Name:") {
		t.Errorf("top of the form should have scrolled off by now:\n%s", text)
	}
}

// On an overflowing short screen a validation error is pinned
// under the header (with the bad field still scrolled into view)
// instead of sitting invisibly at the bottom of the body. When
// everything fits, the error stays on its legacy desktop row.
func TestProviderFormErrorPinnedWhenScrolling(t *testing.T) {
	s := simScreen(t)
	s.SetSize(36, 12)
	st := NewProviderFormState(ProviderFormValues{Kind: "openai"})
	st.Err = "Name is required"
	st.draw(s, "Add provider")
	text := providerFormScreenText(s)
	if !strings.Contains(text, "Name is required") {
		t.Fatalf("pinned error missing on 36x12:\n%s", text)
	}
	if !strings.Contains(text, "Name:") {
		t.Errorf("focused Name field scrolled away alongside the pinned error:\n%s", text)
	}
	lines := screenLines(t, s)
	if row := findScreenLine(lines, "Name is required"); row < 0 || row > 2 {
		t.Errorf("pinned error row = %d, want within the pinned header (rows 0-2)", row)
	}

	s2 := simScreen(t)
	s2.SetSize(80, 24)
	st2 := NewProviderFormState(ProviderFormValues{Kind: "openai"})
	st2.Err = "Name is required"
	st2.draw(s2, "Add provider")
	lines2 := screenLines(t, s2)
	if row := findScreenLine(lines2, "Name is required"); row != providerFormErrY {
		t.Errorf("desktop error row = %d, want legacy row %d", row, providerFormErrY)
	}
}

// At 80x12 (Short but wide) the side-by-side body still fits: no
// scrolling, legacy rows.
func TestProviderFormShortWideNoScroll(t *testing.T) {
	s := simScreen(t)
	s.SetSize(80, 12)
	st := NewProviderFormState(ProviderFormValues{Name: "P", Kind: "openai", BaseURL: "https://x/v1", APIKey: "k"})
	st.Focus = ProviderFieldSave
	st.draw(s, "Add provider")
	if st.scroll != 0 {
		t.Errorf("scroll = %d on 80x12, want 0 (body fits)", st.scroll)
	}
	if st.rows.saveY != providerFormButtonsY {
		t.Errorf("Save row = %d, want legacy %d", st.rows.saveY, providerFormButtonsY)
	}
	text := providerFormScreenText(s)
	for _, want := range []string{"Name:", "Kind:", "Base URL:", "API Key:", "Context Window:", providerSaveButtonText, providerCancelButton} {
		if !strings.Contains(text, want) {
			t.Errorf("80x12 form missing %q:\n%s", want, text)
		}
	}
}

// Degenerate sizes draw without panicking, scroll to the focus,
// and shorten buttons all the way down.
func TestProviderFormExtremelySmallScreens(t *testing.T) {
	s := simScreen(t)
	s.SetSize(20, 5)
	st := NewProviderFormState(ProviderFormValues{Kind: "openai"})
	st.Focus = ProviderFieldSave
	st.draw(s, "Add provider") // must not panic
	if text := providerFormScreenText(s); !strings.Contains(text, providerSaveButtonShort) {
		t.Errorf("20x5 form: focused Save button not visible:\n%s", text)
	}

	s2 := simScreen(t)
	s2.SetSize(36, 3)
	st2 := NewProviderFormState(ProviderFormValues{Name: "P", Kind: "openai"})
	st2.draw(s2, "Add provider") // must not panic
	if text := providerFormScreenText(s2); !strings.Contains(text, "Add provider") {
		t.Errorf("36x3 form lost its pinned title:\n%s", text)
	}
}

// Mouse hit-testing follows the stacked/scrolled rows recorded by
// draw, not the desktop constants.
func TestProviderFormMouseAlignsWithStackedRows(t *testing.T) {
	s := simScreen(t)
	s.SetSize(36, 18)
	st := NewProviderFormState(ProviderFormValues{Name: "MyProv", Kind: "openai", BaseURL: "https://x/v1", APIKey: "k"})
	st.draw(s, "Add provider")
	lines := screenLines(t, s)

	// Tap the Base URL input row: focus + cursor under the tap.
	inputRow := findScreenLine(lines, "https://x/v1")
	if inputRow < 0 {
		t.Fatalf("Base URL input not drawn:\n%s", strings.Join(lines, "\n"))
	}
	st.HandleEvent(tcell.NewEventMouse(st.rows.valueCol+2, inputRow, tcell.Button1, tcell.ModNone))
	if st.Focus != ProviderFieldBaseURL {
		t.Fatalf("tap on input row: focus = %d, want BaseURL", st.Focus)
	}
	if st.cursors[ProviderFieldBaseURL] != 2 {
		t.Errorf("tap on input row: cursor = %d, want 2", st.cursors[ProviderFieldBaseURL])
	}

	// Tap its label row (the row above): focus only.
	labelRow := findScreenLine(lines, "Base URL:")
	if labelRow != inputRow-1 {
		t.Fatalf("label row = %d, input row = %d, want label directly above input", labelRow, inputRow)
	}
	st.Focus = ProviderFieldName
	st.HandleEvent(tcell.NewEventMouse(1, labelRow, tcell.Button1, tcell.ModNone))
	if st.Focus != ProviderFieldBaseURL {
		t.Errorf("tap on label row: focus = %d, want BaseURL", st.Focus)
	}

	// Tap the Kind toggle row: focus + flip. Tap its label row: focus only.
	kindToggleRow := findScreenLine(lines, "openai")
	if kindToggleRow < 0 {
		t.Fatalf("Kind toggle not drawn:\n%s", strings.Join(lines, "\n"))
	}
	st.HandleEvent(tcell.NewEventMouse(3, kindToggleRow, tcell.Button1, tcell.ModNone))
	if st.Focus != ProviderFieldKind || st.Values.Kind != "anthropic" {
		t.Fatalf("tap on toggle row: focus=%d kind=%q, want Kind/anthropic", st.Focus, st.Values.Kind)
	}
	kindLabelRow := findScreenLine(lines, "Kind:")
	st.HandleEvent(tcell.NewEventMouse(1, kindLabelRow, tcell.Button1, tcell.ModNone))
	if st.Values.Kind != "anthropic" {
		t.Errorf("tap on Kind label row flipped the toggle (kind=%q)", st.Values.Kind)
	}

	// Tap Save on its drawn row: submits (values are valid).
	if st.rows.saveY < 0 {
		t.Fatal("Save row not recorded as visible on 36x18")
	}
	saveRow := findScreenLine(lines, "[ Save")
	if saveRow != st.rows.saveY {
		t.Fatalf("recorded Save row %d != drawn row %d", st.rows.saveY, saveRow)
	}
	if done := st.HandleEvent(tcell.NewEventMouse(st.rows.saveX0+1, saveRow, tcell.Button1, tcell.ModNone)); !done || !st.Submitted() {
		t.Fatalf("tap Save at drawn row: done=%v submitted=%v, want submitted", done, st.Submitted())
	}
}

// After scrolling on a short screen, taps still hit the drawn
// (scrolled) rows.
func TestProviderFormMouseAlignsAfterScroll(t *testing.T) {
	s := simScreen(t)
	s.SetSize(36, 12)
	st := NewProviderFormState(ProviderFormValues{Name: "P", Kind: "openai", BaseURL: "https://x/v1", APIKey: "k"})
	st.Focus = ProviderFieldCancel
	st.draw(s, "Add provider")
	lines := screenLines(t, s)
	cancelRow := findScreenLine(lines, providerCancelButton)
	if cancelRow < 0 {
		t.Fatalf("focused Cancel button not visible after scroll:\n%s", strings.Join(lines, "\n"))
	}
	if cancelRow != st.rows.cancelY {
		t.Fatalf("recorded Cancel row %d != drawn row %d", st.rows.cancelY, cancelRow)
	}
	if done := st.HandleEvent(tcell.NewEventMouse(st.rows.cancelX0+1, cancelRow, tcell.Button1, tcell.ModNone)); !done || st.Submitted() {
		t.Fatalf("tap Cancel at drawn row: done=%v submitted=%v, want cancelled", done, st.Submitted())
	}
}

// --- Overlays on mobile sizes -----------------------------------------------

// A picker title longer than a tiny screen is clamped with an
// ellipsis to the inner width instead of running off the edge.
func TestPickOneTinyClampsTitle(t *testing.T) {
	s := simScreen(t)
	s.SetSize(36, 18)
	SetOverlayEventSource(keyEvents(*tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)))
	idx := TcellPickOne(s, "A very long picker title that cannot fit mobile", []string{"alpha", "beta"})
	if idx != -1 {
		t.Fatalf("idx = %d, want -1 (Esc)", idx)
	}
	lines := screenLines(t, s)
	title := strings.TrimRight(lines[0], " ")
	if len([]rune(title)) != 36 || !strings.HasSuffix(title, "…") {
		t.Errorf("tiny picker title = %q (%d cells), want 36 cells ending in ellipsis", title, len([]rune(title)))
	}
	if !strings.Contains(providerFormScreenText(s), "alpha") {
		t.Errorf("tiny picker lost its first item:\n%s", providerFormScreenText(s))
	}
}

// On a short screen the picker shows only the rows that fit.
func TestPickOneShortShowsVisibleRowsOnly(t *testing.T) {
	s := simScreen(t)
	s.SetSize(80, 12)
	var items []string
	for i := 0; i < 20; i++ {
		items = append(items, fmt.Sprintf("item-%02d", i))
	}
	SetOverlayEventSource(keyEvents(*tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)))
	TcellPickOne(s, "Pick", items)
	text := providerFormScreenText(s)
	// PickerRows(80x12) = 9 visible items, then the "(n more ...)" row.
	if !strings.Contains(text, "item-08") || strings.Contains(text, "item-09") {
		t.Errorf("80x12 picker should show items 00..08 only:\n%s", text)
	}
	if !strings.Contains(text, "(11 more ...)") {
		t.Errorf("80x12 picker missing the more-count row:\n%s", text)
	}
}

// TcellField stacks its label above the input on tiny screens.
func TestTcellFieldStacksOnTiny(t *testing.T) {
	s := simScreen(t)
	s.SetSize(36, 18)
	evs := append(runeKeys("abcd"), *tcell.NewEventKey(tcell.KeyEnter, '\r', tcell.ModNone))
	SetOverlayEventSource(keyEvents(evs...))
	v, ok := TcellField(s, "Settings", "Path: ", "")
	if !ok || v != "abcd" {
		t.Fatalf("TcellField = %q,%v, want abcd,true", v, ok)
	}
	lines := screenLines(t, s)
	labelRow := findScreenLine(lines, "Path:")
	if labelRow < 0 || strings.Contains(lines[labelRow], "abcd") {
		t.Fatalf("label row should be on its own row:\n%s", strings.Join(lines, "\n"))
	}
	if labelRow+1 >= len(lines) || !strings.Contains(lines[labelRow+1], "abcd") {
		t.Errorf("input row below the label missing the typed text:\n%s", strings.Join(lines, "\n"))
	}
}

// The full-screen reasoning meter clamps its header, meter, and
// hint to a tiny screen.
func TestReasoningMeterTinyClamps(t *testing.T) {
	s := simScreen(t)
	s.SetSize(36, 18)
	SetOverlayEventSource(keyEvents(*tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)))
	state := &ReasoningMeterState{
		ScopeLabel: "(some very long model/provider scope label)",
		Enabled:    true,
		Levels:     []string{"low", "medium", "high"},
		Index:      1,
	}
	if action := TcellReasoningMeter(s, state); action != "cancel" {
		t.Fatalf("action = %q, want cancel (Esc)", action)
	}
	lines := screenLines(t, s)
	for y, ln := range lines {
		if got := len([]rune(strings.TrimRight(ln, " "))); got > 36 {
			t.Errorf("row %d is %d cells wide on a 36-col screen: %q", y, got, ln)
		}
	}
	header := strings.TrimRight(lines[0], " ")
	if !strings.Contains(header, "Reasoning") || !strings.HasSuffix(header, "…") {
		t.Errorf("tiny meter header = %q, want Reasoning clamped with ellipsis", header)
	}
	text := providerFormScreenText(s)
	for _, want := range []string{"medium", "Enter save"} {
		if !strings.Contains(text, want) {
			t.Errorf("tiny meter missing %q:\n%s", want, text)
		}
	}
}

// --- Quick menus on mobile widths -------------------------------------------

func TestQuickMenusClampToTinyWidth(t *testing.T) {
	th := ThemeByName("default")
	long := strings.Repeat("verylongsegment/", 6) + "file.txt"

	vision := &VisionQuickMenu{Model: "a-very-long-vision-model-name-for-mobile", Enabled: true}
	for _, ln := range vision.Render(th, 36) {
		if got := visibleLen(stripANSI(ln)); got > 36 {
			t.Errorf("vision line %d cells > 36: %q", got, stripANSI(ln))
		}
	}
	if joined := stripANSI(strings.Join(vision.Render(th, 36), "\n")); !strings.Contains(joined, "Vision") || !strings.Contains(joined, "model:") {
		t.Errorf("tiny vision header lost its parts:\n%s", joined)
	}

	reas := &ReasoningQuickMenu{ScopeLabel: "(some very long scope label here)", Enabled: true, Index: 1}
	for _, ln := range reas.Render(th, 36) {
		if got := visibleLen(stripANSI(ln)); got > 36 {
			t.Errorf("reasoning line %d cells > 36: %q", got, stripANSI(ln))
		}
	}
	if joined := stripANSI(strings.Join(reas.Render(th, 36), "\n")); !strings.Contains(joined, "Reasoning") || !strings.Contains(joined, "●") {
		t.Errorf("tiny reasoning meter lost its parts:\n%s", joined)
	}

	out := &OutsideWriteQuickMenu{Path: "/home/u/" + long, Index: 2}
	for _, w := range []int{36, 50} {
		lines := out.Render(th, w)
		for _, ln := range lines {
			if got := visibleLen(stripANSI(ln)); got > w {
				t.Errorf("outside-write line at width %d is %d cells: %q", w, got, stripANSI(ln))
			}
		}
		joined := stripANSI(strings.Join(lines, "\n"))
		if !strings.Contains(joined, "Outside workspace write") || !strings.Contains(joined, "file.txt") {
			t.Errorf("outside-write at width %d lost the warning or filename:\n%s", w, joined)
		}
	}
}
