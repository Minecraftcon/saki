package components

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const myThemeJSON = `{
  "name": "my-theme",
  "grad_from": [203, 166, 247],
  "grad_to":   [137, 180, 250],
  "dim":       "#9399b2",
  "bold":      "#f5e0dc",
  "accent":    "#89b4fa",
  "error":     "#f38ba8",
  "diff_add_fg": "#a6e3a1",
  "diff_add_bg": "#1e2c26",
  "diff_del_fg": "#f38ba8",
  "diff_del_bg": "#341c28"
}`

func TestParseThemeFileFull(t *testing.T) {
	th, err := ParseThemeFile([]byte(myThemeJSON), Themes[0])
	if err != nil {
		t.Fatalf("ParseThemeFile: %v", err)
	}
	if th.Name != "my-theme" {
		t.Errorf("Name = %q, want my-theme", th.Name)
	}
	if th.GradFrom != (RGB{203, 166, 247}) || th.GradTo != (RGB{137, 180, 250}) {
		t.Errorf("gradient = %v -> %v", th.GradFrom, th.GradTo)
	}
	cases := map[string]string{
		"Dim":       th.Dim,
		"Bold":      th.Bold,
		"Accent":    th.Accent,
		"Border":    th.Border,
		"Error":     th.Error,
		"DiffAddFg": th.DiffAddFg,
		"DiffAddBg": th.DiffAddBg,
		"DiffDelFg": th.DiffDelFg,
		"DiffDelBg": th.DiffDelBg,
	}
	want := map[string]string{
		"Dim":       "\033[38;2;147;153;178m",
		"Bold":      "\033[1;38;2;245;224;220m", // bold attribute + hex color
		"Accent":    "\033[38;2;137;180;250m",
		"Border":    "\033[38;2;147;153;178m", // border derives from dim
		"Error":     "\033[38;2;243;139;168m",
		"DiffAddFg": "\033[38;2;166;227;161m",
		"DiffAddBg": "\033[48;2;30;44;38m",
		"DiffDelFg": "\033[38;2;243;139;168m",
		"DiffDelBg": "\033[48;2;52;28;40m",
	}
	for k, w := range want {
		if cases[k] != w {
			t.Errorf("%s = %q, want %q", k, cases[k], w)
		}
	}
	if th.Gradient("x") != "\033[38;2;203;166;247mx"+Reset {
		t.Errorf("Gradient = %q", th.Gradient("x"))
	}
}

func TestParseThemeFileDiffFallbackAndHexGrad(t *testing.T) {
	th, err := ParseThemeFile([]byte(`{
		"name":"bare","grad_from":"#cba6f7","grad_to":"89b4fa",
		"dim":"#9399b2","bold":[245,224,220],"accent":"#89b4fa","error":"#f38ba8",
		"diff_add_fg":"#a6e3a1"
	}`), Themes[0])
	if err != nil {
		t.Fatalf("ParseThemeFile: %v", err)
	}
	if th.GradFrom != (RGB{203, 166, 247}) || th.GradTo != (RGB{137, 180, 250}) {
		t.Errorf("hex gradient = %v -> %v", th.GradFrom, th.GradTo)
	}
	if th.Bold != "\033[1;38;2;245;224;220m" {
		t.Errorf("array bold = %q", th.Bold)
	}
	def := Themes[0]
	if th.DiffAddFg != "\033[38;2;166;227;161m" {
		t.Errorf("DiffAddFg = %q, want parsed hex", th.DiffAddFg)
	}
	// Omitted diff colors fall back to default, per-field.
	if th.DiffAddBg != def.DiffAddBg || th.DiffDelFg != def.DiffDelFg || th.DiffDelBg != def.DiffDelBg {
		t.Errorf("omitted diff colors = %q/%q/%q, want default %q/%q/%q",
			th.DiffAddBg, th.DiffDelFg, th.DiffDelBg, def.DiffAddBg, def.DiffDelFg, def.DiffDelBg)
	}
}

func TestParseThemeFileRejectsBad(t *testing.T) {
	base := `"name":"x","grad_from":[0,0,0],"grad_to":[1,1,1],"dim":"#000000","bold":"#ffffff","accent":"#89b4fa","error":"#f38ba8"`
	bad := map[string]string{
		"missing accent": `{"name":"x","grad_from":[0,0,0],"grad_to":[1,1,1],"dim":"#000000","bold":"#fff","error":"#f38ba8"}`,
		"bad hex":        `{"name":"x","grad_from":[0,0,0],"grad_to":[1,1,1],"dim":"#zzzzzz","bold":"#ffffff","accent":"#000000","error":"#111111"}`,
		"short array":    `{"name":"x","grad_from":[0,0],"grad_to":[1,1,1],"dim":"#000000","bold":"#ffffff","accent":"#000000","error":"#111111"}`,
		"out of range":   `{"name":"x","grad_from":[0,0,256],"grad_to":[1,1,1],"dim":"#000000","bold":"#ffffff","accent":"#000000","error":"#111111"}`,
		"bad diff":       `{` + base + `,"diff_add_bg":"nope"}`,
		"missing name":   `{"grad_from":[0,0,0],"grad_to":[1,1,1],"dim":"#000000","bold":"#ffffff","accent":"#000000","error":"#111111"}`,
	}
	for name, doc := range bad {
		if _, err := ParseThemeFile([]byte(doc), Themes[0]); err == nil {
			t.Errorf("%s: expected error, got nil", name)
		}
	}
}

func writeTheme(t *testing.T, dir, file, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadCustomThemesFromDir(t *testing.T) {
	dir := t.TempDir()
	// Filename-derived name, hex gradient.
	writeTheme(t, dir, "zzz-bare.json", `{"grad_from":"#cba6f7","grad_to":[137,180,250],"dim":"#9399b2","bold":"#f5e0dc","accent":"#89b4fa","error":"#f38ba8"}`)
	writeTheme(t, dir, "aaa-my.json", myThemeJSON)
	writeTheme(t, dir, "broken.json", `{"name":"broken","grad_from":[0,0,0]}`)
	writeTheme(t, dir, "ignore.txt", myThemeJSON)
	if err := os.Mkdir(filepath.Join(dir, "nested.json"), 0o755); err != nil {
		t.Fatal(err)
	}

	themes, err := LoadCustomThemesFromDir(dir)
	if err == nil || !strings.Contains(err.Error(), "broken.json") {
		t.Fatalf("err = %v, want broken.json skipped with error", err)
	}
	if len(themes) != 2 {
		t.Fatalf("got %d themes, want 2: %+v", len(themes), themes)
	}
	if themes[0].Name != "my-theme" || themes[1].Name != "zzz-bare" {
		t.Errorf("order/names = %q, %q; want my-theme (from aaa-my.json), zzz-bare (filename)", themes[0].Name, themes[1].Name)
	}

	if themes, err := LoadCustomThemesFromDir(filepath.Join(dir, "missing")); themes != nil || err != nil {
		t.Errorf("missing dir = %v, %v; want nil, nil", themes, err)
	}
}

func TestLoadCustomThemesDuplicateName(t *testing.T) {
	dir := t.TempDir()
	writeTheme(t, dir, "a.json", myThemeJSON)
	writeTheme(t, dir, "b.json", myThemeJSON) // same "name":"my-theme"
	themes, err := LoadCustomThemesFromDir(dir)
	if err == nil {
		t.Fatal("expected duplicate error")
	}
	if len(themes) != 1 {
		t.Errorf("got %d themes, want first file wins (1)", len(themes))
	}
}

func TestCustomThemeRegisteredAndShadows(t *testing.T) {
	custom, err := ParseThemeFile([]byte(myThemeJSON), Themes[0])
	if err != nil {
		t.Fatal(err)
	}
	shadow := custom
	shadow.Name = "catppuccin" // shadows a built-in

	customMu.Lock()
	oldThemes, oldLoaded := customThemes, customThemesLoaded
	customThemes = []Theme{custom, shadow}
	customThemesLoaded = true
	customMu.Unlock()
	defer func() {
		customMu.Lock()
		customThemes, customThemesLoaded = oldThemes, oldLoaded
		customMu.Unlock()
	}()

	if got := ThemeByName("my-theme"); got.Accent != custom.Accent {
		t.Errorf("ThemeByName(my-theme).Accent = %q, want %q", got.Accent, custom.Accent)
	}
	if got := ThemeByName("catppuccin"); got.Border != custom.Border {
		t.Errorf("custom catppuccin should shadow built-in (Border %q vs %q)", got.Border, custom.Border)
	}
	if got := ThemeByName("no-such-theme"); got.Name != "default" {
		t.Errorf("unknown theme = %q, want default fallback", got.Name)
	}
	names := ThemeNames()
	seen := map[string]int{}
	for _, n := range names {
		seen[n]++
	}
	for n, c := range seen {
		if c != 1 {
			t.Errorf("ThemeNames contains %q %d times", n, c)
		}
	}
	if seen["my-theme"] != 1 || seen["catppuccin"] != 1 {
		t.Errorf("ThemeNames = %v, want my-theme + single catppuccin", names)
	}
	// Tool errors must use the custom error color, not the generic red.
	out := FormatToolResultBlock("run_command", []byte(`{"command":"false"}`), "error: exit 1", false, custom, 80)
	if !strings.Contains(out, custom.Error) || strings.Contains(out, "\033[31m") {
		t.Errorf("failed tool call = %q, want theme error %q", out, custom.Error)
	}
}

func TestReloadCustomThemesFromConfigDir(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	dir := filepath.Join(xdg, "saki", "themes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeTheme(t, dir, "my-theme.json", myThemeJSON)

	customMu.Lock()
	oldThemes, oldLoaded := customThemes, customThemesLoaded
	customMu.Unlock()
	defer func() {
		customMu.Lock()
		customThemes, customThemesLoaded = oldThemes, oldLoaded
		customMu.Unlock()
	}()

	themes, err := ReloadCustomThemes()
	if err != nil {
		t.Fatalf("ReloadCustomThemes: %v", err)
	}
	if len(themes) != 1 || themes[0].Name != "my-theme" {
		t.Fatalf("themes = %+v, want [my-theme]", themes)
	}
	found := false
	for _, n := range ThemeNames() {
		found = found || n == "my-theme"
	}
	if !found {
		t.Errorf("ThemeNames missing my-theme: %v", ThemeNames())
	}
}

// Built-ins carry explicit model/user text colors: model text is the
// Accent lightened halfway toward Bold (raw accent read too dark for
// output text), user text tracks Bold. They are separate fields even
// where the values coincide (default's greys).
func TestBuiltinsSeparateModelUserText(t *testing.T) {
	for _, th := range Themes[:5] {
		if want := lightenModelText(th.AccentRGB, th.BoldRGB); th.ModelTextRGB != want {
			t.Errorf("%s: ModelTextRGB = %v, want lightened accent %v", th.Name, th.ModelTextRGB, want)
		}
		if th.UserTextRGB != th.BoldRGB {
			t.Errorf("%s: UserTextRGB = %v, want BoldRGB %v", th.Name, th.UserTextRGB, th.BoldRGB)
		}
		if th.ModelText == "" || th.UserText == "" {
			t.Errorf("%s: ModelText/UserText ANSI must be set explicitly", th.Name)
		}
		if th.ModelTextColor() != th.ModelTextRGB || th.UserTextColor() != th.UserTextRGB {
			t.Errorf("%s: resolved colors don't match explicit values", th.Name)
		}
	}
	nord := ThemeByName("nord")
	if nord.ModelTextRGB == nord.UserTextRGB {
		t.Error("nord: model and user text colors should differ")
	}
	def := ThemeByName("default")
	if def.ModelTextRGB != def.UserTextRGB {
		t.Error("default: model and user text are explicitly the same grey")
	}
}

const themeBaseJSON = `{
  "name": "test-theme",
  "grad_from": "#101010", "grad_to": "#202020",
  "dim": "#303030", "bold": "#445566", "accent": "#112233", "error": "#ff0000"
}`

func TestParseThemeFileModelUserFallbacks(t *testing.T) {
	bold := RGB{0x44, 0x55, 0x66}

	// Omitted: model falls back to accent lightened halfway toward
	// bold, user falls back to bold.
	th, err := ParseThemeFile([]byte(themeBaseJSON), Themes[0])
	if err != nil {
		t.Fatal(err)
	}
	wantModel := RGB{42, 59, 76} // blend(#112233, #445566, 0.5), truncated per channel
	if th.ModelTextRGB != wantModel || th.UserTextColor() != bold {
		t.Errorf("fallbacks = model %v user %v, want lightened accent %v bold %v", th.ModelTextRGB, th.UserTextColor(), wantModel, bold)
	}

	// Only model_text defined: user still falls back to bold.
	withModel := `{"name":"t2","grad_from":"#101010","grad_to":"#202020","dim":"#303030","bold":"#445566","accent":"#112233","error":"#ff0000","model_text":"#aabbcc"}`
	th, err = ParseThemeFile([]byte(withModel), Themes[0])
	if err != nil {
		t.Fatal(err)
	}
	if th.ModelTextRGB != (RGB{0xaa, 0xbb, 0xcc}) {
		t.Errorf("ModelTextRGB = %v, want explicit #aabbcc", th.ModelTextRGB)
	}
	if th.UserTextColor() != bold {
		t.Errorf("UserTextColor = %v, want fallback bold %v", th.UserTextColor(), bold)
	}

	// Same color explicitly defined twice is allowed.
	same := `{"name":"t3","grad_from":"#101010","grad_to":"#202020","dim":"#303030","bold":"#445566","accent":"#112233","error":"#ff0000","model_text":"#aabbcc","user_text":"#aabbcc"}`
	th, err = ParseThemeFile([]byte(same), Themes[0])
	if err != nil {
		t.Fatal(err)
	}
	if th.ModelTextRGB != (RGB{0xaa, 0xbb, 0xcc}) || th.UserTextRGB != (RGB{0xaa, 0xbb, 0xcc}) {
		t.Errorf("same-twice = model %v user %v, want both #aabbcc", th.ModelTextRGB, th.UserTextRGB)
	}
}

func TestMarkdownUsesModelTextColor(t *testing.T) {
	th := ThemeByName("nord")
	th.ModelTextRGB = RGB{1, 2, 3}
	th.UserTextRGB = RGB{9, 9, 9}
	cfg := glamourStyleForTheme(th)
	if cfg.Document.Color == nil || *cfg.Document.Color != "#010203" {
		t.Errorf("Document.Color = %v, want #010203 (model text)", cfg.Document.Color)
	}
	if cfg.LinkText.Color == nil || *cfg.LinkText.Color != "#010203" {
		t.Errorf("LinkText.Color = %v, want #010203 (model text)", cfg.LinkText.Color)
	}
}

func TestUserTextANSIFallbacks(t *testing.T) {
	// Explicit ANSI wins.
	th := Theme{UserText: "\033[31m", UserTextRGB: RGB{1, 2, 3}, BoldRGB: RGB{4, 5, 6}}
	if got := th.UserTextANSI(); got != "\033[31m" {
		t.Errorf("UserTextANSI = %q, want explicit", got)
	}
	// RGB (explicit or bold fallback) renders as truecolor fg.
	th = Theme{BoldRGB: RGB{4, 5, 6}}
	if got := th.UserTextANSI(); got != "\033[38;2;4;5;6m" {
		t.Errorf("UserTextANSI = %q, want truecolor of BoldRGB", got)
	}
	// Nothing set: Accent ANSI.
	th = Theme{Accent: "\033[37m"}
	if got := th.UserTextANSI(); got != "\033[37m" {
		t.Errorf("UserTextANSI = %q, want Accent fallback", got)
	}
}
