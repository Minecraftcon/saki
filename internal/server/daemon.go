package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// DaemonState tracks a background saki serve process.
type DaemonState struct {
	PID       int    `json:"pid"`
	URL       string `json:"url"`
	TargetDir string `json:"target_dir,omitempty"`
	Version   string `json:"version,omitempty"`
}

// BinaryFingerprint returns a fast build/binary stamp (size:mtime) for the
// current executable so stale daemons can be detected and replaced.
func BinaryFingerprint() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	info, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
}

// StopAndWaitDaemon stops the running daemon and waits briefly for it to exit.
func StopAndWaitDaemon(st DaemonState) {
	_ = StopDaemon()
	for i := 0; i < 20; i++ {
		if !DaemonHealthy(st) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func daemonStatePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, ".saki")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(dir, "daemon.json"), nil
}

// StartDaemon spawns the current binary in the background with `serve` and records its PID/URL.
func StartDaemon(host string, port int, args []string) (DaemonState, error) {
	statePath, err := daemonStatePath()
	if err != nil {
		return DaemonState{}, err
	}
	logPath := filepath.Join(filepath.Dir(statePath), "daemon.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return DaemonState{}, err
	}

	exe, err := os.Executable()
	if err != nil {
		_ = logFile.Close()
		return DaemonState{}, err
	}

	cmdArgs := append([]string{"serve"}, args...)
	cmd := exec.Command(exe, cmdArgs...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return DaemonState{}, err
	}
	_ = logFile.Close()

	// 0.0.0.0/:: are bind addresses, not connectable destinations; record
	// the loopback URL so `status`/health checks actually reach the daemon.
	urlHost := host
	if host == "0.0.0.0" || host == "::" {
		urlHost = "127.0.0.1"
	}
	targetDir := ""
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--target" {
			targetDir = args[i+1]
			break
		}
	}
	st := DaemonState{
		PID:       cmd.Process.Pid,
		URL:       fmt.Sprintf("http://%s:%d", urlHost, port),
		TargetDir: targetDir,
		Version:   BinaryFingerprint(),
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	if err := os.WriteFile(statePath, append(b, '\n'), 0o644); err != nil {
		return st, err
	}
	return st, nil
}

// LoadDaemonState reads ~/.saki/daemon.json.
func LoadDaemonState() (DaemonState, error) {
	statePath, err := daemonStatePath()
	if err != nil {
		return DaemonState{}, err
	}
	data, err := os.ReadFile(statePath)
	if err != nil {
		return DaemonState{}, err
	}
	var st DaemonState
	if err := json.Unmarshal(data, &st); err != nil {
		return DaemonState{}, err
	}
	return st, nil
}

// StopDaemon sends SIGTERM to the recorded daemon process and removes daemon.json.
func StopDaemon() error {
	st, err := LoadDaemonState()
	if err != nil {
		return err
	}
	proc, err := os.FindProcess(st.PID)
	if err == nil {
		_ = proc.Signal(syscall.SIGTERM)
	}
	statePath, _ := daemonStatePath()
	_ = os.Remove(statePath)
	return nil
}

// DaemonHealthy checks whether the recorded daemon responds to /health.
func DaemonHealthy(st DaemonState) bool {
	if st.URL == "" {
		return false
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(st.URL + "/health")
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
