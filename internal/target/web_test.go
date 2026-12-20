package target

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"saki/internal/config"
)

func testWebTarget() *WebTarget { return &WebTarget{client: http.DefaultClient} }

func TestSearchTinyFishParsesAndAuthenticates(t *testing.T) {
	var gotKey, gotQ string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-API-Key")
		gotQ = r.URL.Query().Get("query")
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		fmt.Fprint(w, `{"query":"science facts","results":[
			{"position":1,"title":"Facts One","url":"https://a.example/1","snippet":"first"},
			{"position":2,"title":"Facts Two","url":"https://a.example/2","snippet":"second"},
			{"position":3,"title":"Facts Three","url":"https://a.example/3","snippet":"third"}
		],"total_results":3,"page":0}`)
	}))
	defer srv.Close()

	pc := config.WebProviderConfig{APIKey: "tf-key", BaseURL: srv.URL}
	out, err := testWebTarget().searchTinyFish(context.Background(), pc, "science facts", 2)
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "tf-key" {
		t.Errorf("X-API-Key = %q, want tf-key", gotKey)
	}
	if gotQ != "science facts" {
		t.Errorf("query param = %q", gotQ)
	}
	if !strings.Contains(out, "1. Facts One") || !strings.Contains(out, "https://a.example/2") {
		t.Errorf("unexpected output:\n%s", out)
	}
	if strings.Contains(out, "Facts Three") {
		t.Errorf("max_results=2 not enforced:\n%s", out)
	}
}

func TestSearchTinyFishHTTPErrorSurfaced(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"code":"INVALID_API_KEY","message":"bad key"}}`)
	}))
	defer srv.Close()

	pc := config.WebProviderConfig{APIKey: "wrong", BaseURL: srv.URL}
	out, _ := testWebTarget().searchTinyFish(context.Background(), pc, "q", 5)
	if !strings.Contains(out, "401 INVALID_API_KEY") || !strings.Contains(out, "bad key") {
		t.Errorf("want surfaced API error, got: %s", out)
	}
}

func TestKeyedProvidersNoSilentFallback(t *testing.T) {
	w := testWebTarget()
	ctx := context.Background()

	// Unset env placeholder: ExpandEnvVars leaves it literal -> explicit error.
	t.Setenv("TINYFISH_API_KEY", "")
	out, _ := w.searchTinyFish(ctx, config.WebProviderConfig{APIKey: "{TINYFISH_API_KEY}"}, "q", 5)
	if !strings.Contains(out, "{TINYFISH_API_KEY}") || !strings.Contains(out, "TINYFISH_API_KEY environment variable") {
		t.Errorf("placeholder: got %q", out)
	}

	// Missing key: explicit error, NOT a DuckDuckGo fallback.
	out, _ = w.searchTinyFish(ctx, config.WebProviderConfig{}, "q", 5)
	if !strings.Contains(out, "no API key is set") {
		t.Errorf("tinyfish missing key: got %q", out)
	}
	out, _ = w.searchTavily(ctx, config.WebProviderConfig{}, "q", 5)
	if !strings.Contains(out, "tavily is configured but no API key") {
		t.Errorf("tavily missing key: got %q", out)
	}
	out, _ = w.searchBrave(ctx, config.WebProviderConfig{}, "q", 5)
	if !strings.Contains(out, "brave is configured but no API key") {
		t.Errorf("brave missing key: got %q", out)
	}
	out, _ = w.fetchTinyFish(ctx, config.WebProviderConfig{}, "https://example.com")
	if !strings.Contains(out, "no API key is set") {
		t.Errorf("tinyfish fetch missing key: got %q", out)
	}
}

func TestSearchTinyFishEnvPlaceholderExpanded(t *testing.T) {
	t.Setenv("TINYFISH_API_KEY", "env-secret")
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-API-Key")
		fmt.Fprint(w, `{"results":[{"position":1,"title":"T","url":"https://x.example","snippet":"s"}]}`)
	}))
	defer srv.Close()

	pc := config.WebProviderConfig{APIKey: "{TINYFISH_API_KEY}", BaseURL: srv.URL}
	if _, err := testWebTarget().searchTinyFish(context.Background(), pc, "q", 5); err != nil {
		t.Fatal(err)
	}
	if gotKey != "env-secret" {
		t.Errorf("X-API-Key = %q, want expanded env value", gotKey)
	}
}

// Execute must attribute results to the provider that actually served
// them, so models don't misreport e.g. TinyFish results as DuckDuckGo.
func TestExecuteAnnotatesProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"results":[{"position":1,"title":"T","url":"https://x.example","snippet":"s"}]}`)
	}))
	defer srv.Close()

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, err := config.Dir()
	if err != nil {
		t.Fatal(err)
	}
	webJSON := fmt.Sprintf(`{"search_provider":"tinyfish","fetch_provider":"direct","providers":{"tinyfish":{"api_key":"k","base_url":%q}}}`, srv.URL)
	if err := os.WriteFile(filepath.Join(dir, "web.json"), []byte(webJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := testWebTarget().Execute(context.Background(), "web",
		json.RawMessage(`{"action":"search","query":"q","max_results":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "[web search via tinyfish]\n") {
		t.Errorf("search annotation missing: %q", out)
	}

	// Errors are not annotated (they already name the provider).
	out, err = testWebTarget().Execute(context.Background(), "web",
		json.RawMessage(`{"action":"search","query":"q","provider":"brave"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "error:") || strings.Contains(out, "[web search via") {
		t.Errorf("error result should be unannotated error text: %q", out)
	}
}

func TestFetchTinyFishParses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-API-Key"); got != "tf-key" {
			t.Errorf("X-API-Key = %q", got)
		}
		fmt.Fprint(w, `{"results":[{"title":"Example","url":"https://example.com","text":"# Example Domain\nbody"}],"errors":[]}`)
	}))
	defer srv.Close()

	// BaseURL host-swap: api.search. -> api.fetch. must not corrupt a
	// non-TinyFish test host (no "api.search." substring -> unchanged).
	pc := config.WebProviderConfig{APIKey: "tf-key", BaseURL: srv.URL}
	out, err := testWebTarget().fetchTinyFish(context.Background(), pc, "https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Example Domain") {
		t.Errorf("unexpected fetch output: %q", out)
	}
}
