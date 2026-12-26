package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"saki/internal/agent"
	"saki/internal/cli"
	"saki/internal/config"
	"saki/internal/llm"
	"saki/internal/netx"
	"saki/internal/server"
	"saki/internal/target"
	"saki/internal/tui"
)

const version = "0.1.0"

// ensureDaemon returns the URL of a healthy saki daemon, starting one
// in the background if needed. The TUI then runs as a thin client of
// that daemon (see tui.Options.ServerURL). Returns "" on failure, in
// which case the TUI falls back to direct in-process mode.
func ensureDaemon(cfg config.Config, targetDir, provider, model, baseURL, httpURL, mcpCmd string) string {
	wantVer := server.BinaryFingerprint()
	if st, err := server.LoadDaemonState(); err == nil && server.DaemonHealthy(st) {
		if st.TargetDir != "" && st.TargetDir != targetDir {
			// Another directory's daemon is already running on the default port;
			// run this TUI independently in targetDir instead of locking onto it.
			return ""
		}
		if wantVer == "" || st.Version == wantVer {
			return st.URL
		}
		log.Printf("daemon: version changed (%q -> %q); replacing pid %d", st.Version, wantVer, st.PID)
		server.StopAndWaitDaemon(st)
	}
	args := []string{
		"--target", targetDir,
		"--provider", provider,
		"--model", model,
		"--host", cfg.Host,
		"--port", strconv.Itoa(cfg.Port),
	}
	if baseURL != "" {
		args = append(args, "--base-url", baseURL)
	}
	if httpURL != "" {
		args = append(args, "--http", httpURL)
	}
	if mcpCmd != "" {
		args = append(args, "--mcp", mcpCmd)
	}
	st, err := server.StartDaemon(cfg.Host, cfg.Port, args)
	if err != nil {
		log.Printf("daemon: start failed (%v); running TUI direct", err)
		return ""
	}
	for i := 0; i < 30; i++ {
		if server.DaemonHealthy(st) {
			return st.URL
		}
		time.Sleep(100 * time.Millisecond)
	}
	log.Printf("daemon: started (pid %d) but not healthy yet; TUI will retry on use", st.PID)
	return st.URL
}

// stdinOutsideWriteApprover is the passive-mode (saki run) human-in-the-loop
// approver for outside-workspace writes: the same four choices as the TUI
// quick-menu, answered on stdin. Empty answer/EOF denies once.
func stdinOutsideWriteApprover(r *bufio.Reader) target.OutsideWriteApprover {
	return func(_ context.Context, absPath string) target.OutsideWriteDecision {
		fmt.Fprintf(os.Stderr, "\nsaki: agent wants to write outside the workspace:\n  %s\n  1) Yes  2) No  3) Don't ask again, Yes  4) Don't ask again, No\nchoice [2]: ", absPath)
		line, err := r.ReadString('\n')
		if err != nil && strings.TrimSpace(line) == "" {
			return target.DenyOutsideOnce
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "1", "y", "yes":
			return target.AllowOutsideOnce
		case "3", "ya", "always", "allow":
			return target.AllowOutsideAlways
		case "4", "na", "never", "deny":
			return target.DenyOutsideAlways
		default: // "2", "n", "no", "" (Enter), anything else
			return target.DenyOutsideOnce
		}
	}
}

func envTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func main() {
	debug.SetMemoryLimit(64 << 20)
	cfg := config.Default()

	var (
		targetDir  string
		httpURL    string
		mcpCmd     string
		provider   string
		model      string
		baseURL    string
		host       string
		port       int
		verbose    bool
		daemon     bool
		unsafeFlag bool
		continueID string
		iface      string
		dns        string
		serverURL  string
		direct     bool
	)

	fs := flag.NewFlagSet("saki", flag.ExitOnError)
	fs.StringVar(&targetDir, "target", cfg.Target, "Local directory target")
	fs.StringVar(&httpURL, "http", "", "Optional HTTP/REST base URL target")
	fs.StringVar(&mcpCmd, "mcp", "", "Optional MCP stdio server command (e.g. 'npx -y ...')")
	fs.StringVar(&provider, "provider", cfg.Provider, "LLM provider (openai, anthropic, gemini)")
	fs.StringVar(&model, "model", cfg.Model, "Model name")
	fs.StringVar(&baseURL, "base-url", cfg.BaseURL, "Custom provider base URL")
	fs.StringVar(&host, "host", cfg.Host, "HTTP server host")
	fs.IntVar(&port, "port", cfg.Port, "HTTP server port")
	fs.BoolVar(&verbose, "v", false, "Verbose tool call output")
	fs.BoolVar(&daemon, "daemon", false, "Run saki serve in the background")
	fs.BoolVar(&unsafeFlag, "unsafe", false, "UNSAFE: disable workspace scoping + human-in-the-loop; agent may read/write any path (env SAKI_UNSAFE)")
	fs.StringVar(&iface, "interface", cfg.Interface, "Egress network interface for outbound API calls")
	fs.StringVar(&dns, "dns", cfg.DNS, "DNS servers for outbound calls (comma-separated, overrides system resolvers)")
	fs.StringVar(&serverURL, "server", cfg.ServerURL, "saki serve daemon URL for TUI backend operations (e.g. http://127.0.0.1:17890)")
	fs.BoolVar(&direct, "direct", false, "run the TUI in-process (no daemon); also via SAKI_NO_DAEMON=1")
	fs.StringVar(&continueID, "c", "", "Continue a saved session by ID")
	fs.StringVar(&continueID, "continue", "", "Continue a saved session by ID")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "saki %s — single-binary autonomous agent\n\n", version)
		fmt.Fprintf(os.Stderr, "Usage:\n  saki [tui|serve|run|version] [flags]\n\n")
		fmt.Fprintf(os.Stderr, "Flags:\n")
		fs.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nEnvironment:\n")
		fmt.Fprintf(os.Stderr, "  SAKI_PROVIDER   LLM provider (openai, anthropic, gemini)\n")
		fmt.Fprintf(os.Stderr, "  SAKI_MODEL      Model ID\n")
		fmt.Fprintf(os.Stderr, "  SAKI_API_KEY    Provider API key (or OPENAI_API_KEY / ANTHROPIC_API_KEY / GEMINI_API_KEY)\n")
		fmt.Fprintf(os.Stderr, "  SAKI_BASE_URL   Custom provider base URL\n")
		fmt.Fprintf(os.Stderr, "  SAKI_TARGET     Local directory target\n")
		fmt.Fprintf(os.Stderr, "  SAKI_PORT       HTTP server port\n")
		fmt.Fprintf(os.Stderr, "  SAKI_UNSAFE     1/true/yes/on = --unsafe (disable HIL + workspace scoping)\n")
		fmt.Fprintf(os.Stderr, "  SAKI_INTERFACE  Egress network interface (e.g. tun0) for outbound API calls\n")
		fmt.Fprintf(os.Stderr, "  SAKI_DNS        DNS servers (comma-separated) for outbound calls\n")
		fmt.Fprintf(os.Stderr, "  SAKI_SERVER_URL saki serve daemon URL for TUI backend operations\n")
	}

	cmd := "tui"
	args := os.Args[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd = args[0]
		args = args[1:]
	}
	continueLast := false
	filtered := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if (args[i] == "-c" || args[i] == "--continue") && (i+1 >= len(args) || strings.HasPrefix(args[i+1], "-")) {
			continueLast = true
			continue
		}
		filtered = append(filtered, args[i])
	}
	_ = fs.Parse(filtered)

	// --unsafe (or SAKI_UNSAFE=1/true/yes/on): disable workspace scoping
	// and the human-in-the-loop outside-write gate on the local target.
	unsafeMode := unsafeFlag || envTruthy(os.Getenv("SAKI_UNSAFE"))

	if cmd == "version" {
		fmt.Printf("saki %s\n", version)
		return
	}
	if cmd == "stop" {
		if err := server.StopDaemon(); err != nil {
			log.Fatalf("stop: %v", err)
		}
		fmt.Println("saki daemon stopped")
		return
	}
	if cmd == "status" {
		st, err := server.LoadDaemonState()
		if err != nil {
			fmt.Println("saki daemon: not running")
			return
		}
		if server.DaemonHealthy(st) {
			fmt.Printf("saki daemon: running (pid=%d url=%s)\n", st.PID, st.URL)
		} else {
			fmt.Printf("saki daemon: unreachable (pid=%d url=%s)\n", st.PID, st.URL)
		}
		return
	}

	// Egress interface: validate early so a typo fails fast instead of
	// timing out on every API call, and export it for the provider /
	// target constructors that read it via netx.
	if iface == "" {
		iface = os.Getenv("SAKI_INTERFACE")
	}
	if err := netx.Validate(iface); err != nil {
		log.Fatalf("interface: %v", err)
	}
	if iface != "" {
		_ = os.Setenv("SAKI_INTERFACE", iface)
	}
	cfg.Interface = iface
	if dns == "" {
		dns = os.Getenv("SAKI_DNS")
	}
	if dns != "" {
		_ = os.Setenv("SAKI_DNS", dns)
	}
	cfg.DNS = dns
	cfg.ServerURL = serverURL

	cfg.Target = targetDir
	cfg.Provider = provider
	cfg.Model = model
	cfg.BaseURL = baseURL
	cfg.Host = host
	cfg.Port = port
	if st := config.LoadState(); st.Provider != "" && os.Getenv("SAKI_PROVIDER") == "" && provider == config.Default().Provider {
		cfg.Provider = st.Provider
		if st.Model != "" && os.Getenv("SAKI_MODEL") == "" && model == config.Default().Model {
			cfg.Model = st.Model
		}
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	reg := target.NewRegistry()
	defer reg.Close()
	if cfg.Target != "" {
		lt, err := target.NewLocalTarget(cfg.Target)
		if err != nil {
			log.Fatalf("local target: %v", err)
		}
		lt.SetUnsafe(unsafeMode)
		reg.Register(lt)
		reg.Register(target.NewWebTarget())
	}
	if httpURL != "" {
		reg.Register(target.NewHTTPTarget("http", httpURL))
	}
	if mcpCmd != "" {
		parts := strings.Fields(mcpCmd)
		mt, err := target.NewMCPTarget(ctx, "mcp", parts[0], parts[1:]...)
		if err != nil {
			log.Fatalf("mcp target: %v", err)
		}
		reg.Register(mt)
	}

	// Passive mode: outside-workspace writes prompt on stdin (same four
	// choices as the TUI quick-menu). TUI installs its own approver; serve
	// installs none (outside writes deny by default).
	if cmd == "run" {
		stdin := bufio.NewReader(os.Stdin)
		for _, t := range reg.Targets() {
			if lt, ok := t.(*target.LocalTarget); ok {
				lt.SetOutsideWriteApprover(stdinOutsideWriteApprover(stdin))
				lt.SetOutsideWriteSource("stdin")
			}
		}
	}

	customProviders, _ := config.LoadProviders()
	var prov llm.Provider
	var err error
	if cp, ok := customProviders[cfg.Provider]; ok {
		resolvedKey := config.ExpandEnvVars(cp.APIKey)
		resolvedBase := config.ExpandEnvVars(cp.BaseURL)
		if cp.Kind == "anthropic" {
			prov = llm.NewAnthropicProvider(resolvedKey, resolvedBase)
		} else {
			prov = llm.NewOpenAIProvider(resolvedKey, resolvedBase)
		}
	} else {
		prov, err = llm.NewProvider(cfg.Provider, cfg.APIKey, cfg.BaseURL)
		if err != nil {
			log.Fatalf("provider: %v", err)
		}
	}

	absTarget, _ := filepath.Abs(cfg.Target)
	baseDefaultPrompt := cfg.SystemPrompt
	sysPrompt := agent.BuildRuntimeSystemPrompt(baseDefaultPrompt, absTarget, cfg.Provider, cfg.Model)
	ag := agent.New(prov, reg, cfg.Model, sysPrompt, cfg.MaxTurns)
	ag.SetSystemPromptBuilder(func(_ context.Context, _ *agent.Session, provider, model string) string {
		return agent.BuildRuntimeSystemPrompt(baseDefaultPrompt, absTarget, provider, model)
	})
	if rcfg, rerr := config.LoadReasoningConfig(); rerr == nil {
		if effort, _, enabled := rcfg.Resolve(cfg.Provider, cfg.Model); enabled && effort != "" {
			ag.SetReasoningEffort(effort)
		}
	}

	modelsCfg, _ := config.LoadModels()
	var store *agent.SessionStore
	if st, err := agent.NewSessionStore(absTarget); err == nil {
		store = st
		ag.SetStore(st)
		if continueID != "" {
			sess, serr := st.FindByID(continueID)
			if serr != nil {
				log.Fatalf("continue: %v", serr)
			}
			ag.LoadSession(sess)
		} else if continueLast {
			list, lerr := st.List()
			if lerr != nil || len(list) == 0 {
				log.Fatal("continue: no saved sessions for this directory")
			}
			ag.LoadSession(list[0])
			continueID = list[0].ID
		}
	}

	switch cmd {
	case "serve":
		urlHost := cfg.Host
		if urlHost == "0.0.0.0" || urlHost == "::" {
			urlHost = "127.0.0.1"
		}
		wantURL := fmt.Sprintf("http://%s:%d", urlHost, cfg.Port)
		if st, err := server.LoadDaemonState(); err == nil && st.URL == wantURL && server.DaemonHealthy(st) {
			fmt.Printf("saki serve already running at %s (pid=%d)\n", st.URL, st.PID)
			return
		}
		if daemon {
			var childArgs []string
			for _, a := range filtered {
				if a == "--daemon" || a == "-daemon" || a == "--daemon=true" || a == "-daemon=true" {
					continue
				}
				childArgs = append(childArgs, a)
			}
			st, err := server.StartDaemon(cfg.Host, cfg.Port, childArgs)
			if err != nil {
				log.Fatalf("daemon: %v", err)
			}
			fmt.Printf("saki daemon started (pid=%d url=%s)\n", st.PID, st.URL)
			return
		}
		addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
		srv := server.New(ag)
		suffix := ""
		if cfg.Host == "127.0.0.1" || cfg.Host == "localhost" || cfg.Host == "::1" {
			suffix = " (loopback only; use --host 0.0.0.0 for LAN access)"
		}
		log.Printf("saki %s listening on http://%s (provider=%s model=%s target=%s)%s", version, addr, cfg.Provider, cfg.Model, cfg.Target, suffix)
		httpSrv := &http.Server{Addr: addr, Handler: srv}
		go func() {
			<-ctx.Done()
			_ = httpSrv.Close()
		}()
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server: %v", err)
		}
	case "run":
		prompt := strings.Join(fs.Args(), " ")
		if prompt == "" {
			log.Fatal("usage: saki run [--provider P] [--model M] [--target DIR] [-c [id]] <prompt>")
		}
		if _, err := cli.Run(ctx, cli.RunOptions{
			Agent:     ag,
			SessionID: continueID,
			Prompt:    prompt,
		}); err != nil {
			log.Fatalf("run: %v", err)
		}
	case "tui":
		// Thin-client by default: plain `saki` attaches to (or
		// auto-starts) the serve daemon and only renders; the
		// daemon applies. --direct / SAKI_NO_DAEMON=1 opts back
		// into the legacy in-process mode. `saki serve` is always
		// daemon-only and never starts a TUI.
		if cfg.ServerURL == "" && !direct && os.Getenv("SAKI_NO_DAEMON") == "" {
			cfg.ServerURL = ensureDaemon(cfg, targetDir, provider, model, baseURL, httpURL, mcpCmd)
		}
		if err := tui.Run(ctx, tui.Options{
			Agent:     ag,
			Models:    modelsCfg,
			Store:     store,
			BaseURL:   cfg.BaseURL,
			Verbose:   verbose,
			SessionID: continueID,
			ServerURL: cfg.ServerURL,
		}); err != nil {
			log.Fatalf("tui: %v", err)
		}
	default:
		log.Fatalf("unknown command: %s (expected: tui, serve, run, version)", cmd)
	}
}
