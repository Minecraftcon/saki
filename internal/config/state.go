package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// State persists the user's last selected provider and model.
type State struct {
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

// LoadState reads ~/.config/saki/state.json.
func LoadState() State {
	dir, err := Dir()
	if err != nil {
		return State{}
	}
	data, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		return State{}
	}
	var st State
	_ = json.Unmarshal(data, &st)
	return st
}

// SaveState writes ~/.config/saki/state.json.
func SaveState(st State) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "state.json"), append(b, '\n'), 0o644)
}
