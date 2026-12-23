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

	"saki/internal/llm"
)

// SessionState stores per-session metadata (provider, model, target, mode, goal).
type SessionState struct {
	Provider  string    `json:"provider,omitempty"`
	Model     string    `json:"model,omitempty"`
	Target    string    `json:"target,omitempty"`
	Mode      Mode      `json:"mode,omitempty"`
	Goal      string    `json:"goal,omitempty"`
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

const (
	diffSep     = "\n---diff---\n"
	diffFileSep = "\n---diff-file---\n"
	diffSpillAt = 2048
)

// spillLargeDiffs writes large inline tool diffs to <dir>/diffs/<id>.diff so session.json stays lean.
// It also acts as a migrator for older sessions that stored huge diffs inline.
func spillLargeDiffs(dir string, sess *Session) {
	diffsDir := filepath.Join(dir, "diffs")
	for i := range sess.Messages {
		m := &sess.Messages[i]
		if m.Role != "tool" {
			continue
		}
		prefix, diff, ok := strings.Cut(m.Content, diffSep)
		if !ok || len(diff) < diffSpillAt {
			continue
		}
		if err := os.MkdirAll(diffsDir, 0o755); err != nil {
			continue
		}
		name := slugify(m.ToolCallID)
		if name == "session" {
			name = fmt.Sprintf("diff-%d", i)
		}
		rel := filepath.Join("diffs", name+".diff")
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(diff), 0o644); err == nil {
			m.Content = prefix + diffFileSep + rel
		}
	}
}

// hydrateDiffs restores spilled diff files into memory when loading a session.
func hydrateDiffs(dir string, sess *Session) {
	for i := range sess.Messages {
		m := &sess.Messages[i]
		if m.Role != "tool" {
			continue
		}
		prefix, rel, ok := strings.Cut(m.Content, diffFileSep)
		if !ok {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, strings.TrimSpace(rel)))
		if err != nil {
			continue
		}
		m.Content = prefix + diffSep + string(data)
	}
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
	// Work on a shallow copy of Messages so in-memory diffs stay hydrated.
	clone := &Session{
		ID:         sess.ID,
		Name:       sess.Name,
		Mode:       sess.Mode,
		Goal:       sess.Goal,
		TargetDir:  sess.TargetDir,
		Provider:   sess.Provider,
		Model:      sess.Model,
		Dir:        sess.Dir,
		ScratchDir: sess.ScratchDir,
		CreatedAt:  sess.CreatedAt,
		UpdatedAt:  sess.UpdatedAt,
		Messages:   append([]llm.Message(nil), sess.Messages...),
		Compaction: sess.Compaction,
	}
	spillLargeDiffs(dir, clone)

	data, err := json.MarshalIndent(clone, "", "  ")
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
		Mode:      sess.Mode,
		Goal:      sess.Goal,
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
		hydrateDiffs(sess.Dir, &sess)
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
			hydrateDiffs(sess.Dir, &sess)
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

// Rename updates the name of the session matching id and persists it.
func (s *SessionStore) Rename(id, name string) error {
	if s == nil {
		return nil
	}
	sess, err := s.FindByID(id)
	if err != nil {
		return err
	}
	if sess == nil {
		return fmt.Errorf("session %q not found", id)
	}
	sess.Name = name
	return s.Save(sess)
}

// Delete removes the saved session directory for the session matching id.
func (s *SessionStore) Delete(id string) error {
	if s == nil {
		return nil
	}
	sess, err := s.FindByID(id)
	if err != nil {
		return err
	}
	if sess == nil || sess.Dir == "" {
		return nil
	}
	return os.RemoveAll(sess.Dir)
}
