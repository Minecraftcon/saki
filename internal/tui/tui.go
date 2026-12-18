package tui

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"saki/internal/agent"
	"saki/internal/config"
	"saki/internal/llm"
	"saki/internal/tui/components"
)

const (
	dim   = "\033[2m"
	bold  = "\033[1m"
	reset = "\033[0m"
)

type slashCommand struct {
	name string
	desc string
}

var commands = []slashCommand{
	{name: "/models", desc: "switch active model"},
	{name: "/provider", desc: "switch LLM provider"},
	{name: "/sessions", desc: "list and resume sessions"},
	{name: "/targets", desc: "list attached targets"},
	{name: "/tools", desc: "list available tools"},
	{name: "/clear", desc: "start a new session"},
	{name: "/help", desc: "show available commands"},
	{name: "/exit", desc: "quit saki"},
	{name: "/quit", desc: "quit saki"},
}

// Options configures the TUI.
type Options struct {
	Agent   *agent.Agent
	Models  config.ModelsConfig
	Store   *agent.SessionStore
	BaseURL string
	Verbose bool
}

// Run starts the built-in minimalist terminal UI.
func Run(ctx context.Context, opts Options) error {
	a := opts.Agent
	targets := a.Registry().Targets()
	tools := a.Registry().Tools()

	fmt.Printf("%ssaki%s %s(%s/%s · %d target(s) · %d tool(s))%s\n", bold, reset, dim, a.ProviderName(), a.Model(), len(targets), len(tools), reset)
	fmt.Printf("%sType / for commands%s\n\n", dim, reset)

	sessionID := "tui-default"
	var history []string
	ui := components.NewManager()
	customProviders, _ := config.LoadProviders()
	if opts.Models == nil {
		opts.Models = config.DefaultModels()
	}

	for {
		input, err := readLineWithSuggestions(history)
		if err != nil {
			return err
		}
		input = strings.TrimSpace(input)
		if input == "" {
			continue
		}
		if len(history) == 0 || history[len(history)-1] != input {
			history = append(history, input)
		}

		switch input {
		case "/exit", "/quit":
			return nil
		case "/clear":
			sessionID = fmt.Sprintf("tui-%d", len(a.ListSessions())+1)
			fmt.Printf("%ssession cleared%s\n\n", dim, reset)
			continue
		case "/provider":
			providers := make([]string, 0, len(opts.Models))
			for p := range opts.Models {
				providers = append(providers, p)
			}
			for p := range customProviders {
				if _, ok := opts.Models[p]; !ok {
					providers = append(providers, p)
				}
			}
			sort.Strings(providers)
			menu := append([]string{"+ Add new"}, providers...)
			idx := ui.PickOne("Select provider", menu)
			if idx < 0 {
				continue
			}

			var chosenProv string
			if idx == 0 {
				fmt.Printf("%sNew provider%s\n", bold, reset)
				name, ok := ui.Field("  Name     : ")
				if !ok {
					fmt.Println()
					continue
				}
				base, ok := ui.Field("  API Base : ")
				if !ok {
					fmt.Println()
					continue
				}
				key, ok := ui.Field("  API Key  : ")
				if !ok {
					fmt.Println()
					continue
				}
				name = strings.TrimSpace(name)
				base = strings.TrimSpace(base)
				key = strings.TrimSpace(key)
				if name == "" || base == "" {
					fmt.Printf("%scancelled (name and API base required)%s\n\n", dim, reset)
					continue
				}
				customProviders[name] = config.CustomProvider{Name: name, BaseURL: base, APIKey: key}
				_ = config.SaveProviders(customProviders)

				fmt.Printf("%sfetching models from %s...%s\n", dim, base, reset)
				fetched, ferr := config.FetchOpenAIModels(base, key)
				if ferr != nil || len(fetched) == 0 {
					if ferr != nil {
						fmt.Printf("%scould not fetch models (%v)%s\n", dim, ferr, reset)
					}
					raw, ok := ui.Field("  Models (comma-separated): ")
					if ok {
						for _, m := range strings.Split(raw, ",") {
							if m = strings.TrimSpace(m); m != "" {
								fetched = append(fetched, m)
							}
						}
					}
				} else {
					picked := ui.PickMany("Select models", fetched, nil)
					if len(picked) > 0 {
						fetched = picked
					}
				}
				if len(fetched) > 0 {
					opts.Models[name] = fetched
					_ = config.SaveModels(opts.Models)
				}
				chosenProv = name
			} else {
				chosenProv = providers[idx-1]
			}

			var newProv llm.Provider
			var err error
			if cp, ok := customProviders[chosenProv]; ok {
				newProv = llm.NewOpenAIProvider(cp.APIKey, cp.BaseURL)
			} else {
				apiKey := os.Getenv("SAKI_API_KEY")
				if apiKey == "" {
					switch chosenProv {
					case "anthropic":
						apiKey = os.Getenv("ANTHROPIC_API_KEY")
					case "gemini":
						if apiKey = os.Getenv("GEMINI_API_KEY"); apiKey == "" {
							apiKey = os.Getenv("GOOGLE_API_KEY")
						}
					default:
						apiKey = os.Getenv("OPENAI_API_KEY")
					}
				}
				newProv, err = llm.NewProvider(chosenProv, apiKey, opts.BaseURL)
				if err != nil {
					fmt.Printf("%serror: %v%s\n\n", dim, err, reset)
					continue
				}
			}
			models := opts.Models[chosenProv]
			defaultModel := ""
			if len(models) > 0 {
				defaultModel = models[0]
			}
			a.SetProvider(newProv, defaultModel)
			_ = config.SaveState(config.State{Provider: chosenProv, Model: defaultModel})
			fmt.Printf("%sprovider -> %s%s\n", dim, chosenProv, reset)
			if len(models) > 0 {
				mIdx := ui.PickOne("Select model for "+chosenProv, models)
				if mIdx >= 0 {
					a.SetModel(models[mIdx])
					_ = config.SaveState(config.State{Provider: chosenProv, Model: models[mIdx]})
					fmt.Printf("%smodel -> %s%s\n\n", dim, models[mIdx], reset)
				}
			}
			continue
		case "/models":
			provName := a.ProviderName()
			models := opts.Models[provName]
			_, isCustom := customProviders[provName]
			if len(models) == 0 && !isCustom {
				fmt.Printf("%sno models configured for %s%s\n\n", dim, provName, reset)
				continue
			}
			if isCustom {
				menu := append([]string{"+ Manage / fetch models"}, models...)
				idx := ui.PickOne("Select model ("+provName+")", menu)
				if idx == 0 {
					cp := customProviders[provName]
					fmt.Printf("%sfetching models from %s...%s\n", dim, cp.BaseURL, reset)
					fetched, ferr := config.FetchOpenAIModels(cp.BaseURL, cp.APIKey)
					if ferr != nil {
						fmt.Printf("%serror: %v%s\n\n", dim, ferr, reset)
						continue
					}
					pre := make(map[string]bool, len(models))
					for _, m := range models {
						pre[m] = true
					}
					picked := ui.PickMany("Select models", fetched, pre)
					if len(picked) > 0 {
						opts.Models[provName] = picked
						_ = config.SaveModels(opts.Models)
						a.SetModel(picked[0])
						_ = config.SaveState(config.State{Provider: provName, Model: picked[0]})
						fmt.Printf("%ssaved %d model(s); active -> %s%s\n\n", dim, len(picked), picked[0], reset)
					}
				} else if idx > 0 {
					a.SetModel(models[idx-1])
					_ = config.SaveState(config.State{Provider: provName, Model: models[idx-1]})
					fmt.Printf("%smodel -> %s%s\n\n", dim, models[idx-1], reset)
				}
				continue
			}
			idx := ui.PickOne("Select model ("+provName+")", models)
			if idx >= 0 {
				a.SetModel(models[idx])
				_ = config.SaveState(config.State{Provider: provName, Model: models[idx]})
				fmt.Printf("%smodel -> %s%s\n\n", dim, models[idx], reset)
			}
			continue
		case "/sessions":
			if opts.Store == nil {
				fmt.Printf("%ssession store unavailable%s\n\n", dim, reset)
				continue
			}
			sessions, err := opts.Store.List()
			if err != nil || len(sessions) == 0 {
				fmt.Printf("%sno saved sessions for this directory%s\n\n", dim, reset)
				continue
			}
			labels := make([]string, len(sessions))
			for i, s := range sessions {
				name := s.Name
				if name == "" {
					name = s.ID
				}
				labels[i] = fmt.Sprintf("%-36s  %s", name, s.UpdatedAt.Local().Format("2006-01-02 15:04:05"))
			}
			idx := ui.PickOne("Sessions (current directory)", labels)
			if idx >= 0 {
				resumed := sessions[idx]
				a.LoadSession(resumed)
				sessionID = resumed.ID
				fmt.Printf("%sresumed: %s%s\n\n", dim, labels[idx], reset)
				toolResults := make(map[string]string)
				for _, m := range resumed.Messages {
					if m.Role == llm.RoleTool && m.ToolCallID != "" {
						toolResults[m.ToolCallID] = m.Content
					}
				}
				for _, m := range resumed.Messages {
					switch m.Role {
					case llm.RoleUser:
						fmt.Printf("%s> %s%s\n\n", bold, reset, m.Content)
					case llm.RoleAssistant:
						if m.Content != "" {
							fmt.Printf("%s\n\n", ui.Markdown(m.Content))
						}
						for _, tc := range m.ToolCalls {
							if opts.Verbose {
								fmt.Print(ui.ToolCall(tc.Name, tc.Arguments, true))
							}
							fmt.Print(ui.ToolResult(tc.Name, tc.Arguments, toolResults[tc.ID], opts.Verbose))
						}
					}
				}
			}
			continue
		case "/help":
			for _, c := range commands {
				fmt.Printf("  %s%-10s%s %s%s%s\n", bold, c.name, reset, dim, c.desc, reset)
			}
			fmt.Println()
			continue
		case "/targets":
			for _, t := range a.Registry().Targets() {
				fmt.Printf("  %s[%s]%s %s (%d tools)\n", dim, t.Kind(), reset, t.Name(), len(t.Tools()))
			}
			fmt.Println()
			continue
		case "/tools":
			for _, t := range a.Registry().Tools() {
				fmt.Printf("  %s%s%s — %s\n", bold, t.Name, reset, t.Description)
			}
			fmt.Println()
			continue
		}

		var lastArgs []byte
		toolCount := 0
		sp := ui.Spinner()
		sp.Start("")
		_, err = a.Run(ctx, sessionID, input, func(ev agent.Event) {
			switch ev.Type {
			case "tool_call":
				if ev.ToolCall != nil {
					lastArgs = ev.ToolCall.Arguments
				}
				if ev.ToolName != "set_session_name" && ev.ToolName != "finish_response" {
					toolCount++
					if opts.Verbose {
						sp.Stop()
						fmt.Print(ui.ToolCall(ev.ToolName, lastArgs, true))
						sp.Start(fmt.Sprintf("Preparing toolcalls (%d)", toolCount))
					} else {
						sp.Update(fmt.Sprintf("Preparing toolcalls (%d)", toolCount))
					}
				}
			case "tool_result":
				sp.Stop()
				fmt.Print(ui.ToolResult(ev.ToolName, lastArgs, ev.ToolResult, opts.Verbose))
				sp.Start("")
			case "assistant":
				sp.Stop()
				fmt.Printf("\n%s\n\n", ui.Markdown(ev.Content))
			case "done":
				sp.Stop()
			case "error":
				sp.Stop()
				fmt.Printf("\n%serror: %s%s\n\n", dim, ev.Error, reset)
			}
		})
		sp.Stop()
		if err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

func filterCommands(prefix string) []slashCommand {
	if !strings.HasPrefix(prefix, "/") {
		return nil
	}
	var out []slashCommand
	for _, c := range commands {
		if strings.HasPrefix(c.name, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func readLineWithSuggestions(history []string) (string, error) {
	restore := components.EnterRaw()
	defer restore()

	var buf []byte
	var draft []byte
	cursor := 0
	histIdx := len(history)
	selected := 0
	lastLines := 0

	render := func() {
		if lastLines > 0 {
			fmt.Printf("\033[%dA", lastLines)
		}
		fmt.Printf("\r\033[J%s> %s%s", bold, reset, string(buf))

		matches := filterCommands(string(buf))
		lines := 0
		if len(matches) > 0 {
			if selected >= len(matches) {
				selected = len(matches) - 1
			}
			if selected < 0 {
				selected = 0
			}

			const maxVisible = 4
			start := 0
			if selected >= maxVisible {
				start = selected - maxVisible + 1
			}
			end := start + maxVisible
			if end > len(matches) {
				end = len(matches)
			}

			for i := start; i < end; i++ {
				c := matches[i]
				if i == selected {
					fmt.Printf("\n > %s%s%s %s%s%s", bold, c.name, reset, dim, c.desc, reset)
				} else {
					fmt.Printf("\n - %s%s %s%s", dim, c.name, c.desc, reset)
				}
				lines++
			}
			if remaining := len(matches) - end; remaining > 0 {
				fmt.Printf("\n %s(%d more commands ...)%s", dim, remaining, reset)
				lines++
			}
		}
		lastLines = lines

		// Position cursor on the prompt line at "> " + cursor
		if lastLines > 0 {
			fmt.Printf("\033[%dA", lastLines)
		}
		fmt.Printf("\r\033[%dC", 2+cursor)
	}

	render()

	b := make([]byte, 3)
	for {
		n, err := os.Stdin.Read(b[:1])
		if err != nil || n == 0 {
			return "", err
		}
		ch := b[0]

		switch ch {
		case 3: // Ctrl+C
			if lastLines > 0 {
				fmt.Printf("\033[%dB", lastLines)
			}
			fmt.Print("\n")
			return "/exit", nil
		case '\r', '\n':
			matches := filterCommands(string(buf))
			if len(matches) > 0 && selected >= 0 && selected < len(matches) {
				buf = []byte(matches[selected].name)
			}
			fmt.Printf("\r\033[J%s> %s%s\n", bold, reset, string(buf))
			return string(buf), nil
		case '\t':
			matches := filterCommands(string(buf))
			if len(matches) > 0 && selected >= 0 && selected < len(matches) {
				buf = []byte(matches[selected].name)
				cursor = len(buf)
				selected = 0
			}
		case 127, 8: // Backspace
			if cursor > 0 {
				buf = append(buf[:cursor-1], buf[cursor:]...)
				cursor--
				selected = 0
			}
		case 27: // Escape sequence (arrows or standalone Esc)
			_, _ = os.Stdin.Read(b[1:2])
			if b[1] == '[' {
				_, _ = os.Stdin.Read(b[2:3])
				matches := filterCommands(string(buf))
				switch b[2] {
				case 'A': // Up
					if len(matches) > 0 {
						if selected > 0 {
							selected--
						}
					} else if histIdx > 0 {
						if histIdx == len(history) {
							draft = append([]byte(nil), buf...)
						}
						histIdx--
						buf = []byte(history[histIdx])
						cursor = len(buf)
					}
				case 'B': // Down
					if len(matches) > 0 {
						if selected < len(matches)-1 {
							selected++
						}
					} else if histIdx < len(history) {
						histIdx++
						if histIdx == len(history) {
							buf = append([]byte(nil), draft...)
						} else {
							buf = []byte(history[histIdx])
						}
						cursor = len(buf)
					}
				case 'C': // Right
					if cursor < len(buf) {
						cursor++
					}
				case 'D': // Left
					if cursor > 0 {
						cursor--
					}
				}
			} else {
				// Standalone Esc: clear current input & suggestions
				buf = nil
				cursor = 0
				selected = 0
			}
		default:
			if ch >= 32 && ch < 127 {
				buf = append(buf[:cursor], append([]byte{ch}, buf[cursor:]...)...)
				cursor++
				selected = 0
			}
		}
		// Move back down to bottom of suggestions before next render()
		if lastLines > 0 {
			fmt.Printf("\033[%dB", lastLines)
		}
		render()
	}
}

