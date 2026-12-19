package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// SessionState stores per-session metadata (provider, model, target).
type SessionState struct {
	Provider  string    `json:"provider,omitempty"`
	Model     string    `json:"model,omitempty"`
	Target    string    `json:"target,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// SessionStore persists sessions under ~/.saki/sessions/<YYYY-MM-DD>/<chat-HHMMSS-name>/.
type SessionStore struct {
	baseDir   string
	targetDir string
}

// NewSessionStore creates a SessionStore rooted at ~/.saki/sessions for targetDir.
func NewSessionStore(targetDir string) (*SessionStore, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	baseDir := filepath.Join(home, ".saki", "sessions")
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return nil, err
	}
	return &SessionStore{baseDir: baseDir, targetDir: targetDir}, nil
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonAlnum.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 32 {
		s = strings.Trim(s[:32], "-")
	}
	if s == "" {
		return "session"
	}
	return s
}

func (s *SessionStore) ensureDir(sess *Session) (string, error) {
	if sess.Dir != "" {
		_ = os.MkdirAll(filepath.Join(sess.Dir, "scratch"), 0o755)
		return sess.Dir, nil
	}
	dateDir := sess.CreatedAt.Local().Format("2006-01-02")
	timePart := sess.CreatedAt.Local().Format("150405")
	namePart := slugify(sess.Name)
	dir := filepath.Join(s.baseDir, dateDir, fmt.Sprintf("chat-%s-%s", timePart, namePart))
	if err := os.MkdirAll(filepath.Join(dir, "scratch"), 0o755); err != nil {
		return "", err
	}
	sess.Dir = dir
	sess.ScratchDir = filepath.Join(dir, "scratch")
	return dir, nil
}

// Save writes session.json and state.json to the session's directory.
func (s *SessionStore) Save(sess *Session) error {
	if s == nil || sess == nil {
		return nil
	}
	dir, err := s.ensureDir(sess)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "session.json"), data, 0o644); err != nil {
		return err
	}
	st := SessionState{
		Provider:  sess.Provider,
		Model:     sess.Model,
		Target:    sess.TargetDir,
		UpdatedAt: sess.UpdatedAt,
	}
	stBytes, err := json.MarshalIndent(st, "", "  ")
	if err == nil {
		_ = os.WriteFile(filepath.Join(dir, "state.json"), append(stBytes, '\n'), 0o644)
	}
	return nil
}

// List returns all saved sessions for this target directory, sorted newest first.
func (s *SessionStore) List() ([]*Session, error) {
	var out []*Session
	_ = filepath.WalkDir(s.baseDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "session.json" {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		var sess Session
		if uerr := json.Unmarshal(data, &sess); uerr != nil {
			return nil
		}
		if s.targetDir != "" && sess.TargetDir != "" && sess.TargetDir != s.targetDir {
			return nil
		}
		sess.Dir = filepath.Dir(path)
		sess.ScratchDir = filepath.Join(sess.Dir, "scratch")
		out = append(out, &sess)
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out, nil
}

// FindByID searches all saved sessions for an exact or prefix ID match.
func (s *SessionStore) FindByID(id string) (*Session, error) {
	var found *Session
	_ = filepath.WalkDir(s.baseDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "session.json" {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		var sess Session
		if uerr := json.Unmarshal(data, &sess); uerr != nil {
			return nil
		}
		if sess.ID == id || (len(id) >= 4 && strings.HasPrefix(sess.ID, id)) {
			sess.Dir = filepath.Dir(path)
			sess.ScratchDir = filepath.Join(sess.Dir, "scratch")
			found = &sess
			return filepath.SkipAll
		}
		return nil
	})
	if found == nil {
		return nil, fmt.Errorf("session not found: %s", id)
	}
	return found, nil
}
