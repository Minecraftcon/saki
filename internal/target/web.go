package target

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"saki/internal/config"
	"saki/internal/llm"
)

// WebTarget exposes a single unified `web` tool for both search and fetch,
// defaulting to keyless backends (duckduckgo for search, direct HTTP for fetch)
// with optional keyed backends (tinyfish, tavily, brave) via ~/.config/saki/web.json.
type WebTarget struct {
	client *http.Client
}

// NewWebTarget creates a new WebTarget.
func NewWebTarget() *WebTarget {
	return &WebTarget{
		client: &http.Client{Timeout: 20 * time.Second},
	}
}

func (w *WebTarget) Name() string { return "web" }
func (w *WebTarget) Kind() string { return "web" }

func (w *WebTarget) Tools() []llm.ToolDef {
	return []llm.ToolDef{
		{
			Name:        "web",
			Description: "Search the web or fetch a web page using the providers configured in ~/.config/saki/web.json (keyless duckduckgo for search / direct for fetch by default; keyed tinyfish, tavily, brave). A configured keyed provider that is missing its key or fails returns an explicit error — it never silently falls back to a keyless provider.",
			Parameters:  json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","enum":["search","fetch"]},"query":{"type":"string","description":"Search query (for action=search)."},"url":{"type":"string","description":"URL to fetch (for action=fetch)."},"provider":{"type":"string","description":"Optional provider override: duckduckgo, direct, tinyfish, tavily, brave."},"max_results":{"type":"integer","description":"Maximum search results (default: 5)."}},"required":["action"]}`),
		},
	}
}

func (w *WebTarget) Execute(ctx context.Context, toolName string, args json.RawMessage) (string, error) {
	if toolName != "web" {
		return "", fmt.Errorf("unknown web tool: %s", toolName)
	}
	var p struct {
		Action     string `json:"action"`
		Query      string `json:"query"`
		URL        string `json:"url"`
		Provider   string `json:"provider"`
		MaxResults int    `json:"max_results"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", err
	}
	if p.MaxResults <= 0 {
		p.MaxResults = 5
	}
	cfg, _ := config.LoadWebConfig()

	// Every non-error result is prefixed with the provider that actually
	// served it, so the model/user never has to guess (or misattribute a
	// keyed provider's results to the keyless fallback, or vice versa).
	annotate := func(action, prov, out string) string {
		if strings.HasPrefix(out, "error:") {
			return out
		}
		return fmt.Sprintf("[web %s via %s]\n%s", action, prov, out)
	}

	switch p.Action {
	case "search":
		if strings.TrimSpace(p.Query) == "" {
			return "error: query is required for action=search", nil
		}
		prov := strings.ToLower(p.Provider)
		if prov == "" {
			prov = strings.ToLower(cfg.SearchProvider)
		}
		switch prov {
		case "tavily":
			out, err := w.searchTavily(ctx, cfg.Providers["tavily"], p.Query, p.MaxResults)
			return annotate("search", "tavily", out), err
		case "brave":
			out, err := w.searchBrave(ctx, cfg.Providers["brave"], p.Query, p.MaxResults)
			return annotate("search", "brave", out), err
		case "tinyfish":
			out, err := w.searchTinyFish(ctx, cfg.Providers["tinyfish"], p.Query, p.MaxResults)
			return annotate("search", "tinyfish", out), err
		default:
			out, err := w.searchDuckDuckGo(ctx, p.Query, p.MaxResults)
			return annotate("search", "duckduckgo", out), err
		}

	case "fetch":
		if strings.TrimSpace(p.URL) == "" {
			return "error: url is required for action=fetch", nil
		}
		prov := strings.ToLower(p.Provider)
		if prov == "" {
			prov = strings.ToLower(cfg.FetchProvider)
		}
		switch prov {
		case "tinyfish":
			out, err := w.fetchTinyFish(ctx, cfg.Providers["tinyfish"], p.URL)
			return annotate("fetch", "tinyfish", out), err
		default:
			out, err := w.fetchDirect(ctx, p.URL)
			return annotate("fetch", "direct", out), err
		}

	default:
		return "error: action must be \"search\" or \"fetch\"", nil
	}
}

var (
	reDDGResult = regexp.MustCompile(`(?s)<a[^>]*class="result__a"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	reHTMLTag   = regexp.MustCompile(`<[^>]+>`)
	reScript    = regexp.MustCompile(`(?is)<(script|style)[^>]*>.*?</(script|style)>`)
	reSpaces    = regexp.MustCompile(`[ \t\r]+`)
	reMultiNL   = regexp.MustCompile(`\n{3,}`)
)

func (w *WebTarget) searchDuckDuckGo(ctx context.Context, query string, max int) (string, error) {
	u := "https://html.duckduckgo.com/html/?q=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) saki/0.1")
	resp, err := w.client.Do(req)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return "error: " + err.Error(), nil
	}
	matches := reDDGResult.FindAllStringSubmatch(string(body), max)
	if len(matches) == 0 {
		return "no results found", nil
	}
	var sb strings.Builder
	for i, m := range matches {
		link := html.UnescapeString(m[1])
		title := strings.TrimSpace(html.UnescapeString(reHTMLTag.ReplaceAllString(m[2], "")))
		fmt.Fprintf(&sb, "%d. %s\n   %s\n", i+1, title, link)
	}
	return strings.TrimRight(sb.String(), "\n"), nil
}

var reEnvPlaceholder = regexp.MustCompile(`\{[A-Za-z0-9_]+\}`)

// resolvedKey expands {ENV_VAR} placeholders in a provider API key.
func resolvedKey(pc config.WebProviderConfig) string {
	return strings.TrimSpace(config.ExpandEnvVars(pc.APIKey))
}

// keyError returns a user-actionable error when a keyed provider has no
// usable key: unset, or a {PLACEHOLDER} whose env var is not set
// (ExpandEnvVars leaves those literal). Keyed providers never silently
// fall back to a keyless one — misconfiguration is reported as-is.
func keyError(provider string, pc config.WebProviderConfig) string {
	key := resolvedKey(pc)
	if m := reEnvPlaceholder.FindString(key); m != "" {
		return fmt.Sprintf("error: %s API key placeholder %s was not expanded — set the %s environment variable, or paste a real key in /settings → Tools → Web search keys…", provider, m, strings.Trim(m, "{}"))
	}
	if key == "" {
		return fmt.Sprintf("error: %s is configured but no API key is set — add one in /settings → Tools → Web search keys… (web.json also accepts a {…_API_KEY} placeholder)", provider)
	}
	return ""
}

// httpError formats a non-2xx provider response, preferring the API's
// structured {"error":{"code","message"}} shape when present.
func httpError(provider, action string, resp *http.Response) string {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var parsed struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error.Code != "" {
		return fmt.Sprintf("error: %s %s failed (%d %s): %s", provider, action, resp.StatusCode, parsed.Error.Code, strings.TrimSpace(parsed.Error.Message))
	}
	return fmt.Sprintf("error: %s %s failed (%d): %s", provider, action, resp.StatusCode, strings.TrimSpace(string(body)))
}

func (w *WebTarget) searchTavily(ctx context.Context, pc config.WebProviderConfig, query string, max int) (string, error) {
	if msg := keyError("tavily", pc); msg != "" {
		return msg, nil
	}
	key := resolvedKey(pc)
	base := pc.BaseURL
	if base == "" {
		base = "https://api.tavily.com/search"
	}
	payload, _ := json.Marshal(map[string]any{
		"api_key":     key,
		"query":       query,
		"max_results": max,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base, bytes.NewReader(payload))
	if err != nil {
		return "error: tavily search: " + err.Error(), nil
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.client.Do(req)
	if err != nil {
		return "error: tavily search: " + err.Error(), nil
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return httpError("tavily", "search", resp), nil
	}
	var parsed struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "error: " + err.Error(), nil
	}
	var sb strings.Builder
	for i, r := range parsed.Results {
		fmt.Fprintf(&sb, "%d. %s\n   %s\n   %s\n", i+1, r.Title, r.URL, strings.TrimSpace(r.Content))
	}
	if sb.Len() == 0 {
		return "no results found", nil
	}
	return strings.TrimRight(sb.String(), "\n"), nil
}

func (w *WebTarget) searchBrave(ctx context.Context, pc config.WebProviderConfig, query string, max int) (string, error) {
	if msg := keyError("brave", pc); msg != "" {
		return msg, nil
	}
	key := resolvedKey(pc)
	base := pc.BaseURL
	if base == "" {
		base = "https://api.search.brave.com/res/v1/web/search"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?q="+url.QueryEscape(query)+fmt.Sprintf("&count=%d", max), nil)
	if err != nil {
		return "error: brave search: " + err.Error(), nil
	}
	req.Header.Set("X-Subscription-Token", key)
	req.Header.Set("Accept", "application/json")
	resp, err := w.client.Do(req)
	if err != nil {
		return "error: brave search: " + err.Error(), nil
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return httpError("brave", "search", resp), nil
	}
	var parsed struct {
		Web struct {
			Results []struct {
				Title       string `json:"title"`
				URL         string `json:"url"`
				Description string `json:"description"`
			} `json:"results"`
		} `json:"web"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "error: " + err.Error(), nil
	}
	var sb strings.Builder
	for i, r := range parsed.Web.Results {
		fmt.Fprintf(&sb, "%d. %s\n   %s\n   %s\n", i+1, r.Title, r.URL, strings.TrimSpace(r.Description))
	}
	if sb.Len() == 0 {
		return "no results found", nil
	}
	return strings.TrimRight(sb.String(), "\n"), nil
}

// TinyFish (TinySearch): GET https://api.search.tinyfish.ai/?query=… with
// an X-API-Key header. Returns ranked results (10/page); max_results only
// truncates locally.
func (w *WebTarget) searchTinyFish(ctx context.Context, pc config.WebProviderConfig, query string, max int) (string, error) {
	if msg := keyError("tinyfish", pc); msg != "" {
		return msg, nil
	}
	base := pc.BaseURL
	if base == "" {
		base = "https://api.search.tinyfish.ai"
	}
	u, err := url.Parse(base)
	if err != nil {
		return "error: tinyfish search: " + err.Error(), nil
	}
	q := u.Query()
	q.Set("query", query)
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "error: tinyfish search: " + err.Error(), nil
	}
	req.Header.Set("X-API-Key", resolvedKey(pc))
	req.Header.Set("Accept", "application/json")
	resp, err := w.client.Do(req)
	if err != nil {
		return "error: tinyfish search: " + err.Error(), nil
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return httpError("tinyfish", "search", resp), nil
	}
	var parsed struct {
		Results []struct {
			Position int    `json:"position"`
			Title    string `json:"title"`
			URL      string `json:"url"`
			Snippet  string `json:"snippet"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "error: tinyfish search: bad response: " + err.Error(), nil
	}
	if len(parsed.Results) == 0 {
		return "no results found", nil
	}
	n := len(parsed.Results)
	if max > 0 && n > max {
		n = max
	}
	var sb strings.Builder
	for i := 0; i < n; i++ {
		r := parsed.Results[i]
		fmt.Fprintf(&sb, "%d. %s\n   %s\n   %s\n", i+1, r.Title, r.URL, strings.TrimSpace(r.Snippet))
	}
	return strings.TrimRight(sb.String(), "\n"), nil
}

// TinyFish (TinyFetch): POST https://api.fetch.tinyfish.ai with
// {"urls":[…],"format":"markdown"} and an X-API-Key header. A single
// BaseURL override names the search host; the fetch host is derived by
// swapping api.search. → api.fetch. (unchanged when not present).
func (w *WebTarget) fetchTinyFish(ctx context.Context, pc config.WebProviderConfig, targetURL string) (string, error) {
	if msg := keyError("tinyfish", pc); msg != "" {
		return msg, nil
	}
	base := "https://api.fetch.tinyfish.ai"
	if pc.BaseURL != "" {
		base = strings.Replace(pc.BaseURL, "api.search.", "api.fetch.", 1)
	}
	payload, _ := json.Marshal(map[string]any{"urls": []string{targetURL}, "format": "markdown"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base, bytes.NewReader(payload))
	if err != nil {
		return "error: tinyfish fetch: " + err.Error(), nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", resolvedKey(pc))
	// TinyFetch may render pages in a browser (backend timeout up to
	// 110s); the shared search client timeout is far too short.
	client := &http.Client{Timeout: 150 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "error: tinyfish fetch: " + err.Error(), nil
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return httpError("tinyfish", "fetch", resp), nil
	}
	var parsed struct {
		Results []struct {
			Title string `json:"title"`
			URL   string `json:"url"`
			Text  string `json:"text"`
		} `json:"results"`
		Errors []struct {
			URL    string `json:"url"`
			Error  string `json:"error"`
			Status int    `json:"status,omitempty"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "error: tinyfish fetch: bad response: " + err.Error(), nil
	}
	if len(parsed.Results) > 0 && strings.TrimSpace(parsed.Results[0].Text) != "" {
		text := strings.TrimSpace(parsed.Results[0].Text)
		const maxBytes = 32 * 1024
		if len(text) > maxBytes {
			text = text[:maxBytes] + "\n... (truncated)"
		}
		return text, nil
	}
	if len(parsed.Errors) > 0 {
		e := parsed.Errors[0]
		if e.Status != 0 {
			return fmt.Sprintf("error: tinyfish fetch failed for %s: %s (%d)", e.URL, e.Error, e.Status), nil
		}
		return fmt.Sprintf("error: tinyfish fetch failed for %s: %s", e.URL, e.Error), nil
	}
	return "error: tinyfish fetch returned no content", nil
}

func (w *WebTarget) fetchDirect(ctx context.Context, targetURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) saki/0.1")
	resp, err := w.client.Do(req)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return "error: " + err.Error(), nil
	}
	text := reScript.ReplaceAllString(string(raw), " ")
	text = reHTMLTag.ReplaceAllString(text, " ")
	text = html.UnescapeString(text)
	text = reSpaces.ReplaceAllString(text, " ")
	text = reMultiNL.ReplaceAllString(text, "\n\n")
	text = strings.TrimSpace(text)
	const maxBytes = 32 * 1024
	if len(text) > maxBytes {
		text = text[:maxBytes] + "\n... (truncated)"
	}
	return text, nil
}
