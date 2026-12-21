package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
	"saki/internal/config"
)

// simScreenText extracts the visible text of a simulation screen
// (one line per row), for asserting inline form errors/warnings.
func simScreenText(s tcell.SimulationScreen) string {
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

func tabKey() tcell.Event { return tcell.NewEventKey(tcell.KeyTab, '\t', tcell.ModNone) }

// formFillEvents types a complete valid provider into the blank form
// and activates Save: name, Kind toggled right once, base URL, literal
// API key, context window.
func formFillEvents(name, baseURL, apiKey, context string) []tcell.Event {
	events := keyRunes(name)
	events = append(events, tabKey()) // -> Kind
	events = append(events, tcell.NewEventKey(tcell.KeyRight, 0, tcell.ModNone))
	events = append(events, tabKey()) // -> Base URL
	events = append(events, keyRunes(baseURL)...)
	events = append(events, tabKey()) // -> API Key
	events = append(events, keyRunes(apiKey)...)
	events = append(events, tabKey()) // -> Context Window
	events = append(events, keyRunes(context)...)
	events = append(events, tabKey()) // -> Save
	events = append(events, enterKey())
	return events
}

// Saving the single-screen form in direct mode persists the provider
// and its context window, then starts the existing async fetch.
func TestPickProviderAddNewFormSaveDirect(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ap, _ := simApp(t)

	// Kind toggled once in formFillEvents -> anthropic.
	feedKeys(t, formFillEvents("FormProv", "https://example.invalid/v1", "literal-key", "128K")...)

	ap.pickProviderAddNew()

	cp, ok := ap.customProviders["FormProv"]
	if !ok {
		t.Fatal("customProviders missing FormProv after form save")
	}
	want := config.CustomProvider{Name: "FormProv", Kind: "anthropic", BaseURL: "https://example.invalid/v1", APIKey: "literal-key"}
	if cp != want {
		t.Fatalf("saved provider = %+v, want %+v", cp, want)
	}
	providers, _ := config.LoadProviders()
	if providers["FormProv"] != want {
		t.Fatalf("providers.json entry = %+v, want %+v", providers["FormProv"], want)
	}
	ctxCfg, _ := config.LoadContextConfig()
	if got := ctxCfg.Providers["FormProv"]; got != 128000 {
		t.Fatalf("context.json provider entry = %d, want 128000", got)
	}
	if !ap.fetching {
		t.Fatal("fetching = false, want async model fetch started")
	}
	if ap.fetchCancel != nil {
		ap.fetchCancel()
	}
}

// Esc on the form saves nothing and starts no fetch.
func TestPickProviderAddNewFormCancel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ap, _ := simApp(t)

	events := keyRunes("NopeProv")
	events = append(events, tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone))
	feedKeys(t, events...)

	ap.pickProviderAddNew()

	if _, ok := ap.customProviders["NopeProv"]; ok {
		t.Fatal("provider saved despite Esc cancel")
	}
	if ap.fetching {
		t.Fatal("fetch started despite Esc cancel")
	}
	if tr := ap.transcript.String(); strings.Contains(tr, "NopeProv") {
		t.Fatalf("transcript = %q, want no trace of the cancelled provider", tr)
	}
}

// In remote/ServerURL mode the submitted form goes through the
// existing async daemon flow: createProviderViaServer, then the model
// fetch, with the pending-add continuation (kind/context) intact.
func TestPickProviderAddNewFormSaveRemote(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	var createPayload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/providers":
			_ = json.NewDecoder(r.Body).Decode(&createPayload)
			_, _ = w.Write([]byte(`{"created":true}`))
		case "/v1/models/fetch":
			_, _ = w.Write([]byte(`{"models":["m1","m2"]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"unexpected path"}`))
		}
	}))
	defer srv.Close()

	ap, _ := simApp(t)
	ap.opts.ServerURL = srv.URL
	ap.remote = newRemoteAPI(srv.URL)

	feedKeys(t, formFillEvents("RemoteProv", "https://example.invalid/v1", "literal-key", "128K")...)

	ap.pickProviderAddNew()

	select {
	case res := <-ap.asyncCh:
		if res.kind != asyncFetchModels {
			t.Fatalf("result kind = %v, want asyncFetchModels", res.kind)
		}
		if res.err != nil || res.createErr != nil {
			t.Fatalf("result err=%v createErr=%v, want both nil (fetched=%v)", res.err, res.createErr, res.fetched)
		}
		if res.add == nil {
			t.Fatal("result add = nil, want pending add-provider continuation")
		}
		if res.add.name != "RemoteProv" || res.add.kind != "anthropic" || res.add.contextTokens != 128000 {
			t.Fatalf("pending add = %+v, want RemoteProv/anthropic/128000", res.add)
		}
		if len(res.fetched) != 2 || res.fetched[0] != "m1" || res.fetched[1] != "m2" {
			t.Fatalf("fetched = %v, want [m1 m2]", res.fetched)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for remote create/fetch result")
	}

	if createPayload == nil {
		t.Fatal("daemon never received POST /v1/providers")
	}
	if createPayload["name"] != "RemoteProv" || createPayload["kind"] != "anthropic" ||
		createPayload["base_url"] != "https://example.invalid/v1" || createPayload["api_key"] != "literal-key" ||
		createPayload["context_tokens"] != float64(128000) {
		t.Fatalf("create payload = %v, want RemoteProv/anthropic/base/key/128000", createPayload)
	}
	// The provider is also registered locally, as before.
	if _, ok := ap.customProviders["RemoteProv"]; !ok {
		t.Fatal("customProviders missing RemoteProv after remote save")
	}
}

// Editing an existing custom provider opens the form prefilled;
// saving it unchanged re-runs the fetch flow without inventing a
// context-window entry (its previous context is unknown locally, so
// blank must not clobber it with the 65K new-provider default).
func TestPickProviderEditPrefilledSave(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ap, _ := simApp(t)
	ap.customProviders["NVIDIA NIM"] = config.CustomProvider{
		Name: "NVIDIA NIM", Kind: "openai", BaseURL: "https://example.invalid/v1", APIKey: "test-key",
	}

	// Prefilled form: Tab x5 (Name->Kind->Base URL->API Key->Context->
	// Save), Enter submits as-is.
	events := []tcell.Event{tabKey(), tabKey(), tabKey(), tabKey(), tabKey(), enterKey()}
	feedKeys(t, events...)

	ap.pickProviderEdit("NVIDIA NIM")

	cp := ap.customProviders["NVIDIA NIM"]
	if cp.BaseURL != "https://example.invalid/v1" || cp.APIKey != "test-key" || cp.Kind != "openai" {
		t.Fatalf("edited provider = %+v, want unchanged prefilled values", cp)
	}
	if !ap.fetching {
		t.Fatal("fetching = false, want async model fetch started after edit save")
	}
	if ap.fetchCancel != nil {
		ap.fetchCancel()
	}
	ctxCfg, _ := config.LoadContextConfig()
	if _, ok := ctxCfg.Providers["NVIDIA NIM"]; ok {
		t.Fatal("edit with unknown prior context wrote a context.json entry (would clobber with the 65K default)")
	}
}

// /provider's appended "Edit provider: …" entry opens the form
// prefilled; Esc there changes nothing.
func TestPickProviderMenuEditEntryCancel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ap, _ := simApp(t)

	// Menu: "NVIDIA NIM", "openai", "+ Add new".
	// Press 'e' on "NVIDIA NIM" to open the edit form; Esc cancels it.
	feedKeys(t,
		tcell.NewEventKey(tcell.KeyRune, 'e', tcell.ModNone),
		tcell.NewEventKey(tcell.KeyEscape, 0, tcell.ModNone),
	)

	ap.pickProvider()

	if ap.fetching {
		t.Fatal("fetch started despite cancelling the edit form")
	}
	cp := ap.customProviders["NVIDIA NIM"]
	if cp.BaseURL != "https://integrate.api.nvidia.com/v1" || cp.APIKey != "test-key" {
		t.Fatalf("provider mutated by cancelled edit: %+v", cp)
	}
}
