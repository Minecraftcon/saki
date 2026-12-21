package components

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"saki/internal/config"

	"github.com/gdamore/tcell/v2"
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

// ---------------------------------------------------------------------------
// Single-screen provider form (tcell)
//
// TcellProviderForm replaces the old sequential multi-popup wizard
// (one TcellField per provider attribute) with one screen holding all
// fields at once:
//
//	Name          (text)
//	Kind          (toggle/select: openai / anthropic)
//	Base URL      (text)
//	API Key       (text, {ENV_VAR} placeholders supported, with an inline
//	               warning while the referenced env var is unset)
//	Context Window(text, e.g. 65K / 128K / 1M; empty = config default)
//
//	[ Save & Fetch Models ]  [ Cancel ]
//
// Navigation: Up/Down or Tab/Shift+Tab moves between fields and buttons;
// Left/Right toggles Kind when Kind is focused (and moves the cursor in
// text fields / between the buttons otherwise); Enter advances from a
// field and activates the focused button; Esc cancels. Validation runs
// on Save: Name and Base URL must be non-empty, an unset {ENV_VAR} in
// the API key is rejected via config.UnsetEnvVars, and a non-empty
// context window must parse via config.ParseContextSize. Failures are
// shown inline (and focus moves to the offending field); the form stays
// open. Rendering uses the active overlay theme and redraws cleanly on
// resize (the event loop Syncs the screen, then redraws).
// ---------------------------------------------------------------------------

// Focus positions in the provider form, in tab order.
const (
	ProviderFieldName = iota
	ProviderFieldKind
	ProviderFieldBaseURL
	ProviderFieldAPIKey
	ProviderFieldContextWindow
	ProviderFieldSave
	ProviderFieldCancel
	providerFieldCount
)

// providerKinds are the two provider kinds the Kind toggle cycles through.
var providerKinds = []string{"openai", "anthropic"}

// ProviderFormValues holds the provider form's field contents.
// ContextWindow is the raw text the user typed (e.g. "128K"); it is
// parsed into ContextTokens on a successful validation/submit (empty
// parses to config.DefaultContextTokens). When editing an existing
// provider, ContextTokens may be preset with an empty ContextWindow;
// the form then displays the equivalent size for the user to adjust.
type ProviderFormValues struct {
	Name          string
	Kind          string // "openai" or "anthropic"
	BaseURL       string
	APIKey        string
	ContextWindow string
	ContextTokens int
}

// normalizedKind returns the toggle kind for v: anthropic stays
// anthropic, everything else (including empty/unknown) is openai, which
// matches the historical default.
func (v ProviderFormValues) normalizedKind() string {
	if strings.EqualFold(strings.TrimSpace(v.Kind), "anthropic") {
		return "anthropic"
	}
	return "openai"
}

// validateProviderFormValues trims v, validates it, and on success sets
// ContextTokens. It returns the normalized values, the focus field to
// move to on failure (-1 when valid), and an inline error string (""
// when valid).
func validateProviderFormValues(v ProviderFormValues) (ProviderFormValues, int, string) {
	v.Name = strings.TrimSpace(v.Name)
	v.Kind = strings.ToLower(strings.TrimSpace(v.Kind))
	v.BaseURL = strings.TrimSpace(v.BaseURL)
	v.APIKey = strings.TrimSpace(v.APIKey)
	v.ContextWindow = strings.TrimSpace(v.ContextWindow)
	if v.Kind == "" {
		v.Kind = "openai"
	}
	if v.Name == "" {
		return v, ProviderFieldName, "Name is required"
	}
	if v.BaseURL == "" {
		return v, ProviderFieldBaseURL, "Base URL is required"
	}
	if v.Kind != "openai" && v.Kind != "anthropic" {
		return v, ProviderFieldKind, "Kind must be openai or anthropic"
	}
	if missing := config.UnsetEnvVars(v.APIKey); len(missing) > 0 {
		return v, ProviderFieldAPIKey, fmt.Sprintf("env var %s is not set", missing[0])
	}
	if v.ContextWindow == "" {
		v.ContextTokens = config.DefaultContextTokens
	} else {
		n, err := config.ParseContextSize(v.ContextWindow)
		if err != nil {
			return v, ProviderFieldContextWindow, err.Error()
		}
		v.ContextTokens = n
	}
	return v, -1, ""
}

// ValidateProviderForm validates and normalizes form values without
// drawing anything: it returns the normalized values (with
// ContextTokens parsed) and an inline error string ("" when valid).
// On failure ContextTokens is zeroed so a stale preset cannot leak
// into a save.
func ValidateProviderForm(v ProviderFormValues) (ProviderFormValues, string) {
	out, _, errStr := validateProviderFormValues(v)
	if errStr != "" {
		out.ContextTokens = 0
	}
	return out, errStr
}

// formatContextTokens renders a token count as the exact text the form
// shows when pre-filling an existing provider's context window
// (round thousands become e.g. "65K"/"128K"/"1M"; anything else is the
// plain integer, which ParseContextSize reads back exactly).
func formatContextTokens(n int) string {
	switch {
	case n <= 0:
		return ""
	case n%1_000_000 == 0:
		return fmt.Sprintf("%dM", n/1_000_000)
	case n%1_000 == 0:
		return fmt.Sprintf("%dK", n/1_000)
	default:
		return strconv.Itoa(n)
	}
}

// providerAPIKeyHint is the placeholder hint shown under an empty API
// key field, mirroring the old wizard's per-kind hint.
func providerAPIKeyHint(v ProviderFormValues) string {
	switch {
	case v.normalizedKind() == "anthropic":
		return "{ANTHROPIC_API_KEY}"
	case strings.Contains(strings.ToLower(v.Name), "gemini"):
		return "{GEMINI_API_KEY}"
	default:
		return "{OPENAI_API_KEY}"
	}
}

// ProviderFormState is the interactive state of TcellProviderForm: the
// field values, the current focus, and the last inline error. It is
// exported so the navigation/validation logic can be unit-tested
// without a screen; the tcell loop (TcellProviderFormWithTitle) drives
// it via HandleEvent.
type ProviderFormState struct {
	Values ProviderFormValues
	Focus  int // one of the ProviderField* constants
	Err    string

	done      bool
	submitted bool
	cursors   [providerFieldCount]int // per text field, in runes
	offsets   [providerFieldCount]int // horizontal scroll offset from last draw
	narrow    bool                    // buttons stacked (set by draw)

	// Mobile autoscaling state, refreshed by every draw (see
	// layout.go and draw): the layout in force, the vertical
	// scroll offset of the form body, and where each field/button
	// was actually drawn so mouse hit-testing can use the same
	// rows the user sees. Before the first draw hasRows is false
	// and mouse handling falls back to the fixed desktop rows.
	lastLayout ScreenLayout
	hasLayout  bool
	scroll     int
	rows       providerFormLayoutRows
	hasRows    bool
}

// providerFormLayoutRows records where one frame of the form was
// drawn: screen rows and x spans for every focusable element.
// Screen rows are -1 (the Y fields) or absent (the maps) for
// elements scrolled out of the viewport.
type providerFormLayoutRows struct {
	layout         ScreenLayout
	stacked        bool // labels above inputs (Compact/Tiny)
	prefixW        int  // focus-marker column width in this layout
	margin         int  // leading spaces for title/buttons/etc.
	valueCol       int  // x where text-field input starts
	bodyTop        int  // first body screen row (below pinned header)
	viewport       int  // body rows that fit on screen
	total          int  // total virtual body rows
	scroll         int  // virtual-body scroll offset applied
	fieldY         map[int]int
	screenField    map[int]int // screen row -> field (label or input row)
	inputScreenY   map[int]int // screen row -> field (input rows only)
	saveLabel      string
	cancelLabel    string
	stackedButtons bool
	saveY          int
	cancelY        int
	saveX0         int
	saveX1         int
	cancelX0       int
	cancelX1       int
}

// NewProviderFormState builds a form state from initial values (zero
// values start a blank "add" form). The Kind toggle is normalized to
// openai/anthropic, every text cursor starts at the end of its initial
// text (so editing appends), and a preset ContextTokens with no
// ContextWindow text is displayed as that size.
func NewProviderFormState(initial ProviderFormValues) *ProviderFormState {
	initial.Kind = initial.normalizedKind()
	if strings.TrimSpace(initial.ContextWindow) == "" && initial.ContextTokens > 0 {
		initial.ContextWindow = formatContextTokens(initial.ContextTokens)
	}
	st := &ProviderFormState{Values: initial, Focus: ProviderFieldName}
	for _, f := range []int{ProviderFieldName, ProviderFieldBaseURL, ProviderFieldAPIKey, ProviderFieldContextWindow} {
		st.cursors[f] = len([]rune(st.textValue(f)))
	}
	return st
}

// Submitted reports whether the form finished via Save (as opposed to
// Esc/Cancel, which also finish it via HandleEvent returning true).
func (st *ProviderFormState) Submitted() bool { return st.submitted }

// Done reports whether the form has finished (saved or cancelled).
func (st *ProviderFormState) Done() bool { return st.done }

// Validate runs the save-time validation over the current values: on
// success it stores the normalized values (ContextTokens parsed) and
// clears Err; on failure it stores the inline error in Err and moves
// focus to the offending field. It does not finish the form — the
// Save button handler combines it with submit.
func (st *ProviderFormState) Validate() bool {
	out, field, errStr := validateProviderFormValues(st.Values)
	st.Values = out
	st.clampCursors()
	if errStr != "" {
		st.Err = errStr
		if field >= 0 {
			st.Focus = field
		}
		return false
	}
	st.Err = ""
	return true
}

func (st *ProviderFormState) submit() bool {
	if !st.Validate() {
		return false
	}
	st.done = true
	st.submitted = true
	return true
}

func (st *ProviderFormState) cancel() bool {
	st.done = true
	st.submitted = false
	return true
}

func (st *ProviderFormState) textPtr(field int) *string {
	switch field {
	case ProviderFieldName:
		return &st.Values.Name
	case ProviderFieldBaseURL:
		return &st.Values.BaseURL
	case ProviderFieldAPIKey:
		return &st.Values.APIKey
	case ProviderFieldContextWindow:
		return &st.Values.ContextWindow
	}
	return nil
}

func (st *ProviderFormState) textValue(field int) string {
	if p := st.textPtr(field); p != nil {
		return *p
	}
	return ""
}

func isProviderTextField(field int) bool {
	switch field {
	case ProviderFieldName, ProviderFieldBaseURL, ProviderFieldAPIKey, ProviderFieldContextWindow:
		return true
	}
	return false
}

func (st *ProviderFormState) clampCursors() {
	for f := 0; f < providerFieldCount; f++ {
		n := len([]rune(st.textValue(f)))
		if st.cursors[f] > n {
			st.cursors[f] = n
		}
		if st.cursors[f] < 0 {
			st.cursors[f] = 0
		}
	}
}

func (st *ProviderFormState) focusNext() {
	st.Focus = (st.Focus + 1) % providerFieldCount
}

func (st *ProviderFormState) focusPrev() {
	st.Focus = (st.Focus + providerFieldCount - 1) % providerFieldCount
}

// toggleKind cycles the Kind toggle by dir (+1/-1; with two kinds both
// directions flip to the other one).
func (st *ProviderFormState) toggleKind(dir int) {
	idx := 0
	for i, k := range providerKinds {
		if st.Values.normalizedKind() == k {
			idx = i
			break
		}
	}
	idx = ((idx+dir)%len(providerKinds) + len(providerKinds)) % len(providerKinds)
	st.Values.Kind = providerKinds[idx]
	st.Err = ""
}

func (st *ProviderFormState) insertRune(r rune) {
	p := st.textPtr(st.Focus)
	if p == nil {
		return
	}
	runes := []rune(*p)
	c := st.cursors[st.Focus]
	if c > len(runes) {
		c = len(runes)
	}
	runes = append(runes, 0)
	copy(runes[c+1:], runes[c:])
	runes[c] = r
	*p = string(runes)
	st.cursors[st.Focus] = c + 1
	st.Err = ""
}

func (st *ProviderFormState) backspace() {
	p := st.textPtr(st.Focus)
	if p == nil {
		return
	}
	runes := []rune(*p)
	c := st.cursors[st.Focus]
	if c <= 0 || c > len(runes) {
		return
	}
	*p = string(append(runes[:c-1], runes[c:]...))
	st.cursors[st.Focus] = c - 1
	st.Err = ""
}

func (st *ProviderFormState) deleteRune() {
	p := st.textPtr(st.Focus)
	if p == nil {
		return
	}
	runes := []rune(*p)
	c := st.cursors[st.Focus]
	if c < 0 || c >= len(runes) {
		return
	}
	*p = string(append(runes[:c], runes[c+1:]...))
	st.Err = ""
}

// HandleEvent applies one tcell event to the form and reports whether
// the form is finished afterwards (submitted via the Save button, or
// cancelled via Esc/Ctrl+C/the Cancel button). Resize events are
// ignored here — the screen loop Syncs the screen for them and then
// redraws, which is all a resize needs.
func (st *ProviderFormState) HandleEvent(ev tcell.Event) bool {
	if st.done {
		return true
	}
	if ev == nil { // ctx cancelled (SIGINT): abort so Run can restore the terminal
		st.done = true
		return true
	}
	switch e := ev.(type) {
	case *tcell.EventResize:
		return false
	case *tcell.EventMouse:
		return st.handleMouse(e)
	case *tcell.EventKey:
		return st.handleKey(e)
	}
	return false
}

func (st *ProviderFormState) handleKey(e *tcell.EventKey) bool {
	switch e.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		return st.cancel()
	case tcell.KeyUp:
		st.focusPrev()
	case tcell.KeyDown:
		st.focusNext()
	case tcell.KeyBacktab:
		st.focusPrev()
	case tcell.KeyTab:
		if e.Modifiers()&tcell.ModShift != 0 {
			st.focusPrev()
		} else {
			st.focusNext()
		}
	case tcell.KeyEnter:
		switch st.Focus {
		case ProviderFieldSave:
			return st.submit()
		case ProviderFieldCancel:
			return st.cancel()
		case ProviderFieldKind:
			// Enter on the toggle flips it and moves on, matching
			// Enter's "advance" behaviour in the text fields.
			st.toggleKind(1)
			st.focusNext()
		default:
			st.focusNext()
		}
	case tcell.KeyLeft, tcell.KeyRight:
		dir := 1
		if e.Key() == tcell.KeyLeft {
			dir = -1
		}
		st.leftRight(dir)
	case tcell.KeyHome, tcell.KeyCtrlA:
		if isProviderTextField(st.Focus) {
			st.cursors[st.Focus] = 0
		}
	case tcell.KeyEnd, tcell.KeyCtrlE:
		if isProviderTextField(st.Focus) {
			st.cursors[st.Focus] = len([]rune(st.textValue(st.Focus)))
		}
	case tcell.KeyDelete:
		st.deleteRune()
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		st.backspace()
	case tcell.KeyCtrlU:
		if p := st.textPtr(st.Focus); p != nil {
			*p = ""
			st.cursors[st.Focus] = 0
			st.Err = ""
		}
	case tcell.KeyRune:
		r := e.Rune()
		switch st.Focus {
		case ProviderFieldKind:
			if r == ' ' {
				st.toggleKind(1)
			}
		case ProviderFieldSave:
			if r == ' ' {
				return st.submit()
			}
		case ProviderFieldCancel:
			if r == ' ' {
				return st.cancel()
			}
		default:
			if isProviderTextField(st.Focus) {
				st.insertRune(r)
			}
		}
	}
	return false
}

// leftRight handles Left(-1)/Right(+1) outside the global cases: it
// toggles Kind when Kind is focused, moves between the two buttons
// when a button is focused, and moves the text cursor otherwise.
func (st *ProviderFormState) leftRight(dir int) {
	switch {
	case st.Focus == ProviderFieldKind:
		st.toggleKind(dir)
	case st.Focus == ProviderFieldSave && dir > 0:
		st.Focus = ProviderFieldCancel
	case st.Focus == ProviderFieldCancel && dir < 0:
		st.Focus = ProviderFieldSave
	case isProviderTextField(st.Focus):
		n := len([]rune(st.textValue(st.Focus)))
		st.cursors[st.Focus] += dir
		if st.cursors[st.Focus] < 0 {
			st.cursors[st.Focus] = 0
		}
		if st.cursors[st.Focus] > n {
			st.cursors[st.Focus] = n
		}
	}
}

func (st *ProviderFormState) handleMouse(e *tcell.EventMouse) bool {
	btns := e.Buttons()
	switch {
	case btns&tcell.WheelDown != 0:
		st.focusNext()
		return false
	case btns&tcell.WheelUp != 0:
		st.focusPrev()
		return false
	case btns&tcell.Button1 == 0:
		return false
	}
	x, y := e.Position()
	if st.hasRows {
		// Hit-test against the rows/spans recorded by the last
		// draw, so taps land on the visible (possibly stacked
		// and scrolled) layout rather than the desktop rows.
		r := &st.rows
		if y == r.saveY && x >= r.saveX0 && x < r.saveX1 {
			st.Focus = ProviderFieldSave
			return st.submit()
		}
		if y == r.cancelY && x >= r.cancelX0 && x < r.cancelX1 {
			st.Focus = ProviderFieldCancel
			return st.cancel()
		}
		field, ok := r.screenField[y]
		if !ok {
			return false
		}
		st.Focus = field
		if _, isInput := r.inputScreenY[y]; !isInput {
			return false // tap on a stacked label row: focus only
		}
		if field == ProviderFieldKind {
			st.toggleKind(1) // tapping the toggle flips it, like Left/Right
			return false
		}
		c := st.offsets[field] + (x - r.valueCol)
		if c < 0 {
			c = 0
		}
		if n := len([]rune(st.textValue(field))); c > n {
			c = n
		}
		st.cursors[field] = c
		return false
	}
	// No draw yet (unit tests driving the state directly): fall
	// back to the fixed desktop layout rows below.
	switch y {
	case providerFormNameY, providerFormKindY, providerFormBaseY,
		providerFormKeyY, providerFormContextY:
		field := map[int]int{
			providerFormNameY:    ProviderFieldName,
			providerFormKindY:    ProviderFieldKind,
			providerFormBaseY:    ProviderFieldBaseURL,
			providerFormKeyY:     ProviderFieldAPIKey,
			providerFormContextY: ProviderFieldContextWindow,
		}[y]
		st.Focus = field
		if field == ProviderFieldKind {
			st.toggleKind(1) // tapping the toggle flips it, like Left/Right
			return false
		}
		// Place the text cursor under the tap (last draw's scroll
		// offset, so this also works after horizontal scrolling).
		c := st.offsets[field] + (x - providerFormValueCol)
		if c < 0 {
			c = 0
		}
		if n := len([]rune(st.textValue(field))); c > n {
			c = n
		}
		st.cursors[field] = c
	case providerFormButtonsY:
		if st.narrow {
			sx0, sx1, _, _, sy, _ := providerFormButtonSpans(true)
			if y == sy && x >= sx0 && x < sx1 {
				st.Focus = ProviderFieldSave
				return st.submit()
			}
			return false
		}
		sx0, sx1, cx0, cx1, _, _ := providerFormButtonSpans(false)
		switch {
		case x >= sx0 && x < sx1:
			st.Focus = ProviderFieldSave
			return st.submit()
		case x >= cx0 && x < cx1:
			st.Focus = ProviderFieldCancel
			return st.cancel()
		}
	case providerFormButtonsY + 1:
		if st.narrow {
			_, _, cx0, cx1, _, cy := providerFormButtonSpans(true)
			if y == cy && x >= cx0 && x < cx1 {
				st.Focus = ProviderFieldCancel
				return st.cancel()
			}
		}
	}
	return false
}

// Fixed form layout rows. The API-key warning/error rows are reserved
// even when blank so fields never jump around while typing.
const (
	providerFormTitleY     = 0
	providerFormHintY      = 1
	providerFormNameY      = 2
	providerFormKindY      = 3
	providerFormBaseY      = 4
	providerFormKeyY       = 5
	providerFormKeyWarnY   = 6
	providerFormContextY   = 7
	providerFormErrY       = 8
	providerFormButtonsY   = 9
	providerFormLabelW     = 16 // label column width (incl. colon)
	providerFormPrefixW    = 3  // focus-marker column width (" > " / "   ")
	providerFormValueCol   = providerFormPrefixW + providerFormLabelW
	providerSaveButtonText = "[ Save & Fetch Models ]"
	providerCancelButton   = "[ Cancel ]"
)

// Shortened button labels for widths where even stacked full
// labels overflow. The full labels always win when they fit
// (stacked on narrow screens, as before); shortening is the last
// resort before a button would clip.
const (
	providerSaveButtonShort = "[ Save ]"
	providerSaveButtonTiny  = "[Save]"
)

// providerFormButtonLabels picks the button labels and arrangement
// for a layout so the buttons never clip or overflow: full labels
// side by side when they fit, full labels stacked next, then
// shortened labels side by side or stacked.
func providerFormButtonLabels(layout ScreenLayout) (save, cancel string, stacked bool) {
	margin := 1
	if layout.Tiny {
		margin = 0
	}
	fullSave, fullCancel := providerSaveButtonText, providerCancelButton
	neededFullSide := margin + 2 + len([]rune(fullSave)) + 3 + 2 + len([]rune(fullCancel))
	neededFullStacked := margin + 2 + len([]rune(fullSave))
	neededShortSide := margin + 2 + len([]rune(providerSaveButtonShort)) + 3 + 2 + len([]rune(fullCancel))
	neededShortStacked := margin + 2 + len([]rune(providerSaveButtonShort))
	switch {
	case !layout.Tiny && layout.Width >= neededFullSide:
		return fullSave, fullCancel, false
	case layout.Width >= neededFullStacked:
		return fullSave, fullCancel, true
	case layout.Width >= neededShortSide:
		return providerSaveButtonShort, fullCancel, false
	case layout.Width >= neededShortStacked:
		return providerSaveButtonShort, fullCancel, true
	default:
		return providerSaveButtonTiny, "[Cancel]", true
	}
}

// Virtual body rows of the form. The body starts below the pinned
// title/hint header; virtual row v lands on screen row
// bodyTop+v-scroll. Desktop (side-by-side) rows are numbered to
// match the legacy screen constants (Name at bodyTop+0 = screen 2,
// and so on); stacked rows give every field a label row and an
// input row, with the API-key warning and the error row reserved
// between the fields they belong to and the buttons, exactly as
// on desktop.
func providerFormBodyRowCount(stacked, stackedButtons bool) int {
	if stacked {
		if stackedButtons {
			return 14
		}
		return 13
	}
	if stackedButtons {
		return 9
	}
	return 8
}

// providerFormFieldRows returns the (label, input) virtual rows of
// a field; on the side-by-side layout both are the field's row.
func providerFormFieldRows(field int, stacked bool) (labelRow, inputRow int) {
	if stacked {
		switch field {
		case ProviderFieldName:
			return 0, 1
		case ProviderFieldKind:
			return 2, 3
		case ProviderFieldBaseURL:
			return 4, 5
		case ProviderFieldAPIKey:
			return 6, 7
		case ProviderFieldContextWindow:
			return 9, 10
		}
		return 0, 0
	}
	switch field {
	case ProviderFieldName:
		return 0, 0
	case ProviderFieldKind:
		return 1, 1
	case ProviderFieldBaseURL:
		return 2, 2
	case ProviderFieldAPIKey:
		return 3, 3
	case ProviderFieldContextWindow:
		return 5, 5
	}
	return 0, 0
}

func providerFormWarnRow(stacked bool) int {
	if stacked {
		return 8
	}
	return 4
}

func providerFormErrRow(stacked bool) int {
	if stacked {
		return 11
	}
	return 6
}

func providerFormButtonsRow(stacked bool) int {
	if stacked {
		return 12
	}
	return 7
}

// providerFormFocusVirtualRow is the virtual body row that must
// stay visible for a focus position: the input (or toggle) row
// for fields, the button row for buttons.
func providerFormFocusVirtualRow(focus int, stacked, stackedButtons bool) int {
	switch focus {
	case ProviderFieldSave:
		return providerFormButtonsRow(stacked)
	case ProviderFieldCancel:
		if stackedButtons {
			return providerFormButtonsRow(stacked) + 1
		}
		return providerFormButtonsRow(stacked)
	default:
		_, input := providerFormFieldRows(focus, stacked)
		return input
	}
}

// providerFormHintText is the header hint for a layout, shortened
// on Compact/Tiny widths so it fits instead of being cut off.
func providerFormHintText(layout ScreenLayout) string {
	switch {
	case layout.Tiny:
		return "Tab move · Enter next · Esc cancel"
	case layout.Compact && layout.Width >= 50:
		return "Tab/Up/Down: move · Enter: next · Esc: cancel"
	case layout.Compact:
		return "Tab move · Enter next · Esc cancel"
	default:
		return "Tab/Up/Down: move · Left/Right: toggle Kind · Enter: next/save · Esc: cancel"
	}
}

// providerFormButtonSpans returns the x ranges (marker + label) and
// rows of the two buttons for the current layout, matching what draw
// renders: a 1-space left margin, a 2-cell marker before each label,
// and a 3-space gap between the buttons on the wide layout. On the
// narrow layout the buttons stack (Save above Cancel).
func providerFormButtonSpans(narrow bool) (saveX0, saveX1, cancelX0, cancelX1, saveY, cancelY int) {
	saveX0 = 1
	saveX1 = saveX0 + 2 + len([]rune(providerSaveButtonText))
	cancelX0 = saveX1 + 3
	cancelX1 = cancelX0 + 2 + len([]rune(providerCancelButton))
	saveY = providerFormButtonsY
	cancelY = providerFormButtonsY
	if narrow {
		cancelX0, cancelX1 = saveX0, saveX0+2+len([]rune(providerCancelButton))
		cancelY = providerFormButtonsY + 1
	}
	return
}

// draw renders the whole form for the current state, scaled by
// ComputeScreenLayout (see layout.go):
//
//   - Desktop widths keep the legacy side-by-side layout and rows.
//   - Compact/Tiny widths stack each label above its input so the
//     input gets the full width, tighten the horizontal padding
//     (zero on Tiny), shorten the header hint, and pick button
//     labels that fit (see providerFormButtonLabels).
//   - The title/hint header is pinned; the body scrolls vertically
//     (ScrollToVisible on the focused row) whenever it is taller
//     than the viewport — always true on short terminals — so the
//     focused field or button stays on screen. When the body
//     overflows and an inline error is showing, the error gets its
//     own pinned row under the header so it is never scrolled away
//     from the field it belongs to.
//
// Every field/button row actually drawn is recorded in st.rows
// for mouse hit-testing. It is safe on very small screens: text
// past the right edge is clamped with an ellipsis by drawTextRow.
func (st *ProviderFormState) draw(s tcell.Screen, title string) {
	w, h := s.Size()
	layout := ComputeScreenLayout(w, h)
	st.lastLayout = layout
	st.hasLayout = true
	t := currentOverlayTheme()
	s.SetStyle(tcell.StyleDefault)
	s.Clear()
	st.clampCursors()

	if title == "" {
		title = "Add provider"
	}
	stacked := layout.StackedLabels()
	prefixW := providerFormPrefixW
	if layout.Tiny {
		prefixW = 2
	}
	margin := 1
	if layout.Tiny {
		margin = 0
	}
	marginStr := strings.Repeat(" ", margin)
	valueCol := prefixW + providerFormLabelW
	if stacked {
		valueCol = prefixW
	}
	saveLabel, cancelLabel, stackedButtons := providerFormButtonLabels(layout)
	st.narrow = stackedButtons
	total := providerFormBodyRowCount(stacked, stackedButtons)

	// Pinned header: title row, then hint row. The inline error
	// is pinned too, but only when the body would overflow
	// without it — when everything fits (desktop, most compact
	// screens) it stays on its usual reserved body row.
	headerRows := 0
	if h > 0 {
		headerRows++
	}
	if h > 1 {
		headerRows++
	}
	pinErr := false
	if st.Err != "" && h > 4 && total > h-headerRows {
		pinErr = true
		headerRows++
	}
	viewport := h - headerRows
	if viewport < 0 {
		viewport = 0
	}
	focusVirtual := providerFormFocusVirtualRow(st.Focus, stacked, stackedButtons)
	scroll := ScrollToVisible(focusVirtual, total, viewport, st.scroll)
	st.scroll = scroll

	rows := providerFormLayoutRows{
		layout:         layout,
		stacked:        stacked,
		prefixW:        prefixW,
		margin:         margin,
		valueCol:       valueCol,
		bodyTop:        headerRows,
		viewport:       viewport,
		total:          total,
		scroll:         scroll,
		fieldY:         make(map[int]int),
		screenField:    make(map[int]int),
		inputScreenY:   make(map[int]int),
		saveLabel:      saveLabel,
		cancelLabel:    cancelLabel,
		stackedButtons: stackedButtons,
		saveY:          -1,
		cancelY:        -1,
		saveX0:         margin,
		saveX1:         margin + 2 + len([]rune(saveLabel)),
	}
	if stackedButtons {
		rows.cancelX0 = margin
	} else {
		rows.cancelX0 = rows.saveX1 + 3
	}
	rows.cancelX1 = rows.cancelX0 + 2 + len([]rune(cancelLabel))

	prefixFor := func(focused bool) string {
		if prefixW == 2 {
			if focused {
				return "> "
			}
			return "  "
		}
		if focused {
			return " > "
		}
		return "   "
	}

	// Pinned header.
	if h > providerFormTitleY {
		drawTextRow(s, providerFormTitleY, w, marginStr+t.Gradient(title), tcell.StyleDefault)
	}
	if h > providerFormHintY {
		drawTextRow(s, providerFormHintY, w, fmt.Sprintf("%s%s%s%s", marginStr, t.Dim, providerFormHintText(layout), Reset), tcell.StyleDefault)
	}
	if pinErr {
		drawTextRow(s, 2, w, fmt.Sprintf("%s%s%s%s", marginStr, t.Error, st.Err, Reset), tcell.StyleDefault)
	}

	showCursor := false
	cursorX, cursorY := 0, 0

	visibleY := func(v int) (int, bool) {
		y := headerRows + v - scroll
		if y < headerRows || y >= h {
			return 0, false
		}
		return y, true
	}
	drawBodyLine := func(v int, line string) (int, bool) {
		y, ok := visibleY(v)
		if !ok {
			return 0, false
		}
		drawTextRow(s, y, w, line, tcell.StyleDefault)
		return y, true
	}
	// visibleText returns the window of a text field that fits
	// avail cells, keeping the cursor inside it, and records the
	// field's horizontal scroll offset for mouse hit-testing.
	visibleText := func(field, avail int) (string, int, int) {
		runes := []rune(st.textValue(field))
		cursor := st.cursors[field]
		if avail < 1 {
			avail = 1
		}
		offset := 0
		if len(runes) > avail && cursor >= avail {
			offset = cursor - avail + 1
			if offset > len(runes)-avail {
				offset = len(runes) - avail
			}
			if offset < 0 {
				offset = 0
			}
		}
		st.offsets[field] = offset
		end := offset + avail
		if end > len(runes) {
			end = len(runes)
		}
		return string(runes[offset:end]), offset, cursor
	}
	setCursor := func(y, offset, cursor int) {
		showCursor = true
		cursorY = y
		cursorX = valueCol + (cursor - offset)
		if cursorX < valueCol {
			cursorX = valueCol
		}
		if w > 0 && cursorX > w-1 {
			cursorX = w - 1
		}
	}

	drawTextField := func(field int, label, hint string) {
		labelV, inputV := providerFormFieldRows(field, stacked)
		focused := st.Focus == field
		labelStyle := t.Dim
		if focused {
			labelStyle = t.Accent
		}
		runes := []rune(st.textValue(field))
		if stacked {
			// Label on its own row, input (full width) below it.
			labelLine := prefixFor(focused) + labelStyle + label + Reset
			if y, ok := drawBodyLine(labelV, labelLine); ok {
				rows.screenField[y] = field
			}
			visible, offset, cursor := visibleText(field, w-valueCol)
			line := strings.Repeat(" ", prefixW)
			if focused {
				line += t.Bold + visible + Reset
			} else {
				line += visible
			}
			if len(runes) == 0 && hint != "" {
				line += t.Dim + hint + Reset
			}
			if y, ok := drawBodyLine(inputV, line); ok {
				rows.screenField[y] = field
				rows.inputScreenY[y] = field
				rows.fieldY[field] = y
				if focused {
					setCursor(y, offset, cursor)
				}
			}
			return
		}
		prefix := prefixFor(focused)
		line := prefix + labelStyle + fmt.Sprintf("%-*s", providerFormLabelW, label) + Reset
		visible, offset, cursor := visibleText(field, w-valueCol)
		if focused {
			line += t.Bold + visible + Reset
		} else {
			line += visible
		}
		if len(runes) == 0 && hint != "" {
			line += t.Dim + hint + Reset
		}
		if y, ok := drawBodyLine(inputV, line); ok {
			rows.screenField[y] = field
			rows.inputScreenY[y] = field
			rows.fieldY[field] = y
			if focused {
				setCursor(y, offset, cursor)
			}
		}
	}

	drawTextField(ProviderFieldName, "Name:", "")
	drawTextField(ProviderFieldBaseURL, "Base URL:", "")
	drawTextField(ProviderFieldAPIKey, "API Key:", "")
	drawTextField(ProviderFieldContextWindow, "Context Window:", "65K / 128K / 1M")

	// Kind toggle (between Name and Base URL).
	{
		labelV, inputV := providerFormFieldRows(ProviderFieldKind, stacked)
		focused := st.Focus == ProviderFieldKind
		labelStyle := t.Dim
		if focused {
			labelStyle = t.Accent
		}
		var kinds strings.Builder
		for i, k := range providerKinds {
			if i > 0 {
				kinds.WriteString("   ")
			}
			if st.Values.normalizedKind() == k {
				kinds.WriteString(t.Accent + t.Bold + k + Reset)
			} else {
				kinds.WriteString(t.Dim + k + Reset)
			}
		}
		kindText := kinds.String()
		if focused {
			kindText = t.Border + "< " + Reset + kindText + t.Border + " >" + Reset
		}
		if stacked {
			labelLine := prefixFor(focused) + labelStyle + "Kind:" + Reset
			if y, ok := drawBodyLine(labelV, labelLine); ok {
				rows.screenField[y] = ProviderFieldKind
			}
			toggleLine := strings.Repeat(" ", prefixW) + kindText
			if y, ok := drawBodyLine(inputV, toggleLine); ok {
				rows.screenField[y] = ProviderFieldKind
				rows.inputScreenY[y] = ProviderFieldKind
				rows.fieldY[ProviderFieldKind] = y
			}
		} else {
			line := prefixFor(focused) + labelStyle + fmt.Sprintf("%-*s", providerFormLabelW, "Kind:") + Reset + kindText
			if y, ok := drawBodyLine(inputV, line); ok {
				rows.screenField[y] = ProviderFieldKind
				rows.inputScreenY[y] = ProviderFieldKind
				rows.fieldY[ProviderFieldKind] = y
			}
		}
	}

	// API-key hint / unset-{ENV_VAR} warning row (reserved, see layout).
	if missing := config.UnsetEnvVars(st.Values.APIKey); len(missing) > 0 {
		line := fmt.Sprintf("%s%s%s%s", marginStr, t.Error, "warning: env var "+missing[0]+" is not set", Reset)
		drawBodyLine(providerFormWarnRow(stacked), line)
	} else if strings.TrimSpace(st.Values.APIKey) == "" {
		line := fmt.Sprintf("%s%s%s%s", marginStr, t.Dim, providerAPIKeyHint(st.Values), Reset)
		drawBodyLine(providerFormWarnRow(stacked), line)
	}

	// Inline validation / save error row (reserved; pinned above
	// the body when pinErr took it).
	if st.Err != "" && !pinErr {
		drawBodyLine(providerFormErrRow(stacked), fmt.Sprintf("%s%s%s%s", marginStr, t.Error, st.Err, Reset))
	}

	// Buttons.
	button := func(label string, focused bool) string {
		marker := "  "
		style := t.Dim
		if focused {
			marker = "> "
			style = t.Accent + t.Bold
		}
		return style + marker + label + Reset
	}
	saveBtn := button(saveLabel, st.Focus == ProviderFieldSave)
	cancelBtn := button(cancelLabel, st.Focus == ProviderFieldCancel)
	buttonsV := providerFormButtonsRow(stacked)
	if stackedButtons {
		if y, ok := drawBodyLine(buttonsV, marginStr+saveBtn); ok {
			rows.saveY = y
		}
		if y, ok := drawBodyLine(buttonsV+1, marginStr+cancelBtn); ok {
			rows.cancelY = y
		}
	} else if y, ok := drawBodyLine(buttonsV, marginStr+saveBtn+"   "+cancelBtn); ok {
		rows.saveY = y
		rows.cancelY = y
	}

	st.rows = rows
	st.hasRows = true

	if showCursor && w > 0 {
		s.ShowCursor(cursorX, cursorY)
	} else {
		s.HideCursor()
	}
	s.Show()
}

// TcellProviderForm renders the single-screen provider form on the
// tcell screen and returns the submitted values. The optional initial
// values pre-fill the form (editing an existing provider); a preset
// ContextTokens with no ContextWindow text is shown as that size. It
// returns (values, true) when the user activates Save with valid
// input, and (in-progress values, false) on Esc/Ctrl+C/Cancel — the
// caller must discard the values when ok is false.
func TcellProviderForm(s tcell.Screen, initial ...ProviderFormValues) (ProviderFormValues, bool) {
	vals := ProviderFormValues{Kind: "openai"}
	if len(initial) > 0 {
		vals = initial[0]
	}
	title := "Add provider"
	if strings.TrimSpace(vals.Name) != "" {
		title = "Edit provider"
	}
	return TcellProviderFormWithTitle(s, title, vals, "")
}

// TcellProviderFormWithTitle is TcellProviderForm with an explicit
// title and initial inline error (used to re-show the form after a
// persistence failure with the failure visible inline).
func TcellProviderFormWithTitle(s tcell.Screen, title string, initial ProviderFormValues, initialErr string) (ProviderFormValues, bool) {
	if s == nil {
		return initial, false
	}
	st := NewProviderFormState(initial)
	st.Err = initialErr
	for {
		st.draw(s, title)
		ev := pollOverlayEvent(s)
		if ev == nil { // ctx cancelled (SIGINT): abort so Run can restore the terminal
			return st.Values, false
		}
		switch ev.(type) {
		case *tcell.EventResize:
			s.Sync()
		default:
			if st.HandleEvent(ev) {
				return st.Values, st.Submitted()
			}
		}
	}
}
