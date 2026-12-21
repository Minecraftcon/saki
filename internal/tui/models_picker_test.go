package tui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"saki/internal/agent"
	"saki/internal/config"
	"saki/internal/llm"
	"saki/internal/target"
	"saki/internal/tui/components"
)

// feedKeys installs a fixed overlay event sequence (Esc once drained)
// and restores the default source afterwards.
func feedKeys(t *testing.T, events ...tcell.Event) {
	t.Helper()
	i := 0
	components.SetOverlayEventSource(func() tcell.Event {
		if i >= len(events) {
			return tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone)
		}
		ev := events[i]
		i++
		return ev
	})
	t.Cleanup(func() { components.SetOverlayEventSource(nil) })
}

func keyRunes(s string) []tcell.Event {
	out := make([]tcell.Event, 0, len(s)+1)
	for _, r := range s {
		out = append(out, tcell.NewEventKey(tcell.KeyRune, r, tcell.ModNone))
	}
	return out
}

func enterKey() tcell.Event { return tcell.NewEventKey(tcell.KeyEnter, '\r', tcell.ModNone) }

func simApp(t *testing.T) (*app, tcell.SimulationScreen) {
	t.Helper()
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	s.SetSize(60, 24)
	t.Cleanup(func() { components.SetOverlayEventSource(nil) })
	ag := agent.New(llm.NewOpenAIProvider("test-key", ""), target.NewRegistry(), "gpt-old", "prompt", 0)
	ap := &app{
		ctx:     context.Background(),
		asyncCh: make(chan asyncResult, 4),
		opts: Options{
			Agent: ag,
			Models: config.ModelsConfig{
				"openai":     {"gpt-old", "gpt-new"},
				"NVIDIA NIM": {"nemotron-1"},
			},
		},
		sv: &components.ScreenView{Screen: s},
		customProviders: map[string]config.CustomProvider{
			"NVIDIA NIM": {Name: "NVIDIA NIM", Kind: "openai", BaseURL: "https://integrate.api.nvidia.com/v1", APIKey: "test-key"},
		},
		activeProvName: "openai",
	}
	return ap, s
}

func TestStartupProviderModelFallback(t *testing.T) {
	models := config.ModelsConfig{
		"openai":     {"gpt-a", "gpt-b"},
		"NVIDIA NIM": {"nemotron-1"},
	}
	cases := []struct {
		name                  string
		saved                 config.State
		agentProv, agentModel string
		wantProv, wantModel   string
	}{
		{"saved wins", config.State{Provider: "NVIDIA NIM", Model: "nemotron-1"}, "openai", "gpt-a", "NVIDIA NIM", "nemotron-1"},
		{"saved model empty uses agent model", config.State{Provider: "openai"}, "openai", "gpt-b", "openai", "gpt-b"},
		{"all empty falls back to first configured", config.State{}, "", "", "NVIDIA NIM", "nemotron-1"},
		{"provider without models falls back globally", config.State{Provider: "anthropic"}, "anthropic", "", "NVIDIA NIM", "nemotron-1"},
		{"saved provider empty model falls back to its first", config.State{Provider: "openai"}, "", "", "openai", "gpt-a"},
	}
	for _, tc := range cases {
		prov, model := startupProviderModel(models, tc.saved, tc.agentProv, tc.agentModel)
		if prov != tc.wantProv || model != tc.wantModel {
			t.Errorf("%s: got (%q,%q), want (%q,%q)", tc.name, prov, model, tc.wantProv, tc.wantModel)
		}
	}
	// No configured models anywhere: stays empty rather than inventing one.
	if prov, model := startupProviderModel(config.ModelsConfig{}, config.State{}, "openai", ""); prov != "openai" || model != "" {
		t.Errorf("empty config: got (%q,%q), want (openai,\"\")", prov, model)
	}
}

func TestBuildModelPickerEntriesGroupingBadges(t *testing.T) {
	models := config.ModelsConfig{
		"openai":     {"gpt-old", "gpt-new"},
		"NVIDIA NIM": {"nemotron-1"},
	}
	custom := map[string]config.CustomProvider{
		"NVIDIA NIM": {Name: "NVIDIA NIM", Kind: "openai", BaseURL: "https://integrate.api.nvidia.com/v1", APIKey: "k"},
	}
	caps := config.CapabilitiesConfig{Models: map[string]config.ModelCapability{
		"gpt-new": {Multimodal: true},
	}}
	reasoning := config.ReasoningConfig{
		Providers: map[string]config.ReasoningRule{},
		Models:    map[string]config.ReasoningRule{"gpt-new": {Enabled: true, Effort: "high"}},
	}
	ctxCfg := config.ContextConfig{
		Providers: map[string]int{"openai": 128000},
		Models:    map[string]config.ModelContextConfig{"gpt-old": {Context: 65000}},
	}

	entries := buildModelPickerEntries(models, custom, "openai", "gpt-old", nil, caps, reasoning, ctxCfg)

	// Active provider first (header + its models), then sorted rest.
	if len(entries) == 0 || !entries[0].Header || entries[0].Provider != "openai" {
		t.Fatalf("first entry = %+v, want openai header (active provider first)", entries)
	}
	var active, gptNew, nemotron, add *components.ModelPickerEntry
	for i := range entries {
		e := &entries[i]
		switch {
		case e.AddProvider:
			add = e
		case e.Provider == "openai" && e.Model == "gpt-old":
			active = e
		case e.Provider == "openai" && e.Model == "gpt-new":
			gptNew = e
		case e.Model == "nemotron-1":
			nemotron = e
		}
	}
	if active == nil || !active.Active {
		t.Fatalf("gpt-old entry = %+v, want Active", active)
	}
	if active.Label != "gpt-old [65k]" {
		t.Errorf("gpt-old label = %q, want model-context badge [65k]", active.Label)
	}
	if gptNew == nil || gptNew.Label != "gpt-new [vl] [reason:high] [128k]" {
		t.Errorf("gpt-new label = %v, want vl+reason+provider-context badges", gptNew)
	}
	if nemotron == nil || nemotron.Provider != "NVIDIA NIM" {
		t.Fatalf("nemotron entry = %+v, want NVIDIA NIM group", nemotron)
	}
	if add == nil || add.Label != "+ Add provider..." {
		t.Fatalf("add entry = %+v, want '+ Add provider...'", add)
	}
	if last := entries[len(entries)-1]; !last.AddProvider {
		t.Errorf("last entry = %+v, want AddProvider at the bottom", last)
	}
	// Custom provider group carries its fetch/manage action.
	foundFetch := false
	for _, e := range entries {
		if e.FetchModels && e.Provider == "NVIDIA NIM" {
			foundFetch = true
		}
	}
	if !foundFetch {
		t.Error("missing FetchModels entry for custom provider NVIDIA NIM")
	}

	// Cached registry entries badge from the registry itself.
	reg := map[string]remoteModelRegistryEntry{
		"nemotron-1": {Model: "nemotron-1", Multimodal: true, ContextTokens: 200000, Reasoning: config.ReasoningRule{Enabled: true, Effort: "low"}},
	}
	entries = buildModelPickerEntries(models, custom, "openai", "gpt-old", reg, config.CapabilitiesConfig{}, config.ReasoningConfig{}, config.ContextConfig{})
	for _, e := range entries {
		if e.Model == "nemotron-1" && e.Label != "nemotron-1 [vl] [reason:low] [200k]" {
			t.Errorf("registry nemotron label = %q, want registry badges", e.Label)
		}
	}
}

func TestParseCommaSeparatedModels(t *testing.T) {
	got := parseCommaSeparatedModels("  a-model , b-model,, a-model ,c-model ")
	want := []string{"a-model", "b-model", "c-model"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if got := parseCommaSeparatedModels(" , ,"); len(got) != 0 {
		t.Errorf("empty entry = %v, want none", got)
	}
}

// An unset {ENV_VAR} API key must abort the fetch with a clear
// transcript error instead of sending a placeholder bearer token.
func TestStartFetchModelsUnsetEnvVar(t *testing.T) {
	t.Setenv("SAKI_TEST_MISSING_KEY", "")
	ap, _ := simApp(t)
	ap.startFetchModels("NVIDIA NIM", "https://example.invalid/v1", "{SAKI_TEST_MISSING_KEY}", nil)
	if ap.fetching {
		t.Fatal("fetching = true, want aborted before fetch")
	}
	if tr := ap.transcript.String(); !strings.Contains(tr, "env var SAKI_TEST_MISSING_KEY is not set") {
		t.Fatalf("transcript = %q, want env var warning", tr)
	}
}

// Direct one-step switch: provider+model change together and
// state.json persists both.
func TestSwitchToModelDirect(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ap, _ := simApp(t)

	ap.switchToModel("NVIDIA NIM", "nemotron-1")

	if ap.activeProvName != "NVIDIA NIM" {
		t.Errorf("activeProvName = %q, want NVIDIA NIM", ap.activeProvName)
	}
	if got := ap.opts.Agent.Model(); got != "nemotron-1" {
		t.Errorf("agent model = %q, want nemotron-1", got)
	}
	st := config.LoadState()
	if st.Provider != "NVIDIA NIM" || st.Model != "nemotron-1" {
		t.Errorf("state.json = %+v, want NVIDIA NIM/nemotron-1", st)
	}
	if tr := ap.transcript.String(); !strings.Contains(tr, "provider -> NVIDIA NIM; model -> nemotron-1") {
		t.Errorf("transcript = %q, want combined switch line", tr)
	}
}

// Remote one-step switch goes through switchProvider with both
// fields, and the async landing does not re-open a model picker.
func TestSwitchToModelRemote(t *testing.T) {
	var gotName, gotModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/providers/switch" {
			t.Errorf("path = %s, want /v1/providers/switch", r.URL.Path)
		}
		var req map[string]string
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotName, gotModel = req["name"], req["model"]
		_, _ = w.Write([]byte(`{"active_provider":"NVIDIA NIM","active_model":"nemotron-1"}`))
	}))
	defer srv.Close()

	ap, _ := simApp(t)
	ap.remote = newRemoteAPI(srv.URL)

	ap.switchToModel("NVIDIA NIM", "nemotron-1")

	select {
	case res := <-ap.asyncCh:
		if res.kind != asyncSwitchProvider || res.err != nil {
			t.Fatalf("result = %+v, want asyncSwitchProvider without error", res)
		}
		if res.selProvider != "NVIDIA NIM" || res.selModel != "nemotron-1" {
			t.Fatalf("result provider/model = %q/%q", res.selProvider, res.selModel)
		}
		if res.thenPickModel {
			t.Fatal("thenPickModel = true, want one-step unified switch")
		}
		// Landing the result updates active provider+model, no picker.
		ap.handleAsyncResult(res)
		if ap.activeProvName != "NVIDIA NIM" || ap.remoteActiveModel != "nemotron-1" {
			t.Fatalf("after landing: prov=%q model=%q", ap.activeProvName, ap.remoteActiveModel)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for switch result")
	}
	if gotName != "NVIDIA NIM" || gotModel != "nemotron-1" {
		t.Fatalf("daemon switch payload = %q/%q", gotName, gotModel)
	}
}

// End-to-end unified picker (direct): searching a model under another
// provider switches provider+model in one step.
func TestPickModelUnifiedCrossProvider(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ap, _ := simApp(t)

	events := append(keyRunes("nemotron"), enterKey())
	feedKeys(t, events...)

	ap.pickModel()

	if ap.activeProvName != "NVIDIA NIM" || ap.opts.Agent.Model() != "nemotron-1" {
		t.Fatalf("after pick: prov=%q model=%q, want NVIDIA NIM/nemotron-1", ap.activeProvName, ap.opts.Agent.Model())
	}
	st := config.LoadState()
	if st.Provider != "NVIDIA NIM" || st.Model != "nemotron-1" {
		t.Fatalf("state.json = %+v, want one-step switch persisted", st)
	}
}

// A failed fetch surfaces the exact error, then offers manual
// comma-separated entry which persists the typed models.
func TestFetchFailureManualFallback(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ap, _ := simApp(t)

	events := append(keyRunes("manual-1, manual-2"), enterKey(), enterKey())
	feedKeys(t, events...)

	ap.handleAsyncResult(asyncResult{
		kind:     asyncFetchModels,
		provName: "NVIDIA NIM",
		baseURL:  "https://integrate.api.nvidia.com/v1",
		err:      errors.New("GET https://integrate.api.nvidia.com/v1/models: HTTP 401: bad key"),
	})

	tr := ap.transcript.String()
	if !strings.Contains(tr, "HTTP 401") || !strings.Contains(tr, "bad key") {
		t.Fatalf("transcript = %q, want exact fetch cause", tr)
	}
	got := ap.opts.Models["NVIDIA NIM"]
	if len(got) != 2 || got[0] != "manual-1" || got[1] != "manual-2" {
		t.Fatalf("models after manual entry = %v, want [manual-1 manual-2]", got)
	}
	if ap.opts.Agent.Model() != "manual-1" {
		t.Fatalf("agent model = %q, want manual-1", ap.opts.Agent.Model())
	}
}

// Add-provider with an unset {ENV_VAR} key is rejected by the
// single-screen form's inline validation before anything is saved
// (the form stays open with the error; the drained-event Esc then
// cancels it).
func TestPickProviderAddNewUnsetEnvVar(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("OPENAI_API_KEY", "")
	ap, s := simApp(t)
	tab := tcell.NewEventKey(tcell.KeyTab, '\t', tcell.ModNone)

	events := keyRunes("TestProv")
	events = append(events, tab, tab) // Name -> Kind -> Base URL
	events = append(events, keyRunes("https://example.invalid/v1")...)
	events = append(events, tab) // -> API Key
	events = append(events, keyRunes("{OPENAI_API_KEY}")...)
	events = append(events, tab, tab)   // -> Context Window -> Save
	events = append(events, enterKey()) // Save: inline validation must reject the unset env var
	feedKeys(t, events...)

	ap.pickProviderAddNew()

	if text := simScreenText(s); !strings.Contains(text, "env var OPENAI_API_KEY is not set") {
		t.Fatalf("form screen missing inline env-var error:\n%s", text)
	}
	if _, ok := ap.customProviders["TestProv"]; ok {
		t.Fatal("provider saved despite unset env var key")
	}
	if ap.fetching {
		t.Fatal("fetch started despite unset env var key")
	}
}

// /provider keeps working: pick a provider (two-step: provider, then
// model) in direct mode.
func TestPickProviderExistingFlowPreserved(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ap, _ := simApp(t)

	// Menu: "+ Add new", "NVIDIA NIM", "openai" (sorted). Down to
	// NVIDIA NIM, Enter; then model picker Enter (first model).
	// Menu opens on active provider ("openai"); Up moves to "NVIDIA NIM".
	feedKeys(t,
		tcell.NewEventKey(tcell.KeyUp, 0, tcell.ModNone),
		enterKey(),
		enterKey(),
	)

	ap.pickProvider()

	if ap.activeProvName != "NVIDIA NIM" || ap.opts.Agent.Model() != "nemotron-1" {
		t.Fatalf("after /provider: prov=%q model=%q, want NVIDIA NIM/nemotron-1", ap.activeProvName, ap.opts.Agent.Model())
	}
}

// A fetch returning 0 models also falls back to manual entry.
func TestApplyFetchedModelsZeroManualFallback(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ap, _ := simApp(t)

	events := append(keyRunes("only-model"), enterKey(), enterKey())
	feedKeys(t, events...)

	ap.applyFetchedModels("openai", "https://api.openai.com/v1", nil)

	if tr := ap.transcript.String(); !strings.Contains(tr, "no models returned by https://api.openai.com/v1") {
		t.Fatalf("transcript = %q, want zero-models cause", tr)
	}
	if ap.opts.Agent.Model() != "only-model" {
		t.Fatalf("agent model = %q, want only-model (manual entry)", ap.opts.Agent.Model())
	}
}

// createProviderViaServer failures carry the daemon's exact error.
func TestCreateProviderViaServerErrorSurfaced(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"provider name already exists"}`))
	}))
	defer srv.Close()

	err := createProviderViaServer(context.Background(), srv.URL, &pendingAddProvider{
		name: "Dup", kind: "openai", base: "https://example.invalid/v1", key: "k",
	})
	if err == nil || !strings.Contains(err.Error(), "provider name already exists") {
		t.Fatalf("err = %v, want exact daemon error", err)
	}
}
