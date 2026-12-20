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
			Description: "Search the web or fetch a web page. Defaults to keyless providers (duckduckgo for search, direct for fetch). Optional keyed providers (tinyfish, tavily, brave) can be configured in ~/.config/saki/web.json.",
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

	switch p.Action {
	case "search":
		if strings.TrimSpace(p.Query) == "" {
			return "error: query is required for action=search", nil
		}
		prov := p.Provider
		if prov == "" {
			prov = cfg.SearchProvider
		}
		switch strings.ToLower(prov) {
		case "tavily":
			return w.searchTavily(ctx, cfg.Providers["tavily"], p.Query, p.MaxResults)
		case "brave":
			return w.searchBrave(ctx, cfg.Providers["brave"], p.Query, p.MaxResults)
		case "tinyfish":
			return w.searchTinyFish(ctx, cfg.Providers["tinyfish"], p.Query, p.MaxResults)
		default:
			return w.searchDuckDuckGo(ctx, p.Query, p.MaxResults)
		}

	case "fetch":
		if strings.TrimSpace(p.URL) == "" {
			return "error: url is required for action=fetch", nil
		}
		prov := p.Provider
		if prov == "" {
			prov = cfg.FetchProvider
		}
		switch strings.ToLower(prov) {
		case "tinyfish":
			return w.fetchTinyFish(ctx, cfg.Providers["tinyfish"], p.URL)
		default:
			return w.fetchDirect(ctx, p.URL)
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

func (w *WebTarget) searchTavily(ctx context.Context, pc config.WebProviderConfig, query string, max int) (string, error) {
	key := config.ExpandEnvVars(pc.APIKey)
	if key == "" {
		return w.searchDuckDuckGo(ctx, query, max)
	}
	base := pc.BaseURL
	if base == "" {
		base = "https://api.tavily.com/search"
	}
	payload, _ := json.Marshal(map[string]any{
		"api_key":     key,
		"query":       query,
		"max_results": max,
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.client.Do(req)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	defer resp.Body.Close()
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
	key := config.ExpandEnvVars(pc.APIKey)
	if key == "" {
		return w.searchDuckDuckGo(ctx, query, max)
	}
	base := pc.BaseURL
	if base == "" {
		base = "https://api.search.brave.com/res/v1/web/search"
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"?q="+url.QueryEscape(query)+fmt.Sprintf("&count=%d", max), nil)
	req.Header.Set("X-Subscription-Token", key)
	req.Header.Set("Accept", "application/json")
	resp, err := w.client.Do(req)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	defer resp.Body.Close()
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

func (w *WebTarget) searchTinyFish(ctx context.Context, pc config.WebProviderConfig, query string, max int) (string, error) {
	key := config.ExpandEnvVars(pc.APIKey)
	if key == "" {
		return w.searchDuckDuckGo(ctx, query, max)
	}
	base := pc.BaseURL
	if base == "" {
		base = "https://api.tinyfish.io/v1/search"
	}
	payload, _ := json.Marshal(map[string]any{"query": query, "max_results": max})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := w.client.Do(req)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	return string(data), nil
}

func (w *WebTarget) fetchTinyFish(ctx context.Context, pc config.WebProviderConfig, targetURL string) (string, error) {
	key := config.ExpandEnvVars(pc.APIKey)
	if key == "" {
		return w.fetchDirect(ctx, targetURL)
	}
	base := pc.BaseURL
	if base == "" {
		base = "https://api.tinyfish.io/v1/fetch"
	}
	payload, _ := json.Marshal(map[string]any{"url": targetURL})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := w.client.Do(req)
	if err != nil {
		return "error: " + err.Error(), nil
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 32*1024))
	return string(data), nil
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
