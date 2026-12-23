package components

import (
	"fmt"
	"strings"

	"saki/internal/target"

	"github.com/gdamore/tcell/v2"
)

// DefaultIgnoredDirs aliases target.DefaultIgnoredDirs.
var DefaultIgnoredDirs = target.DefaultIgnoredDirs

// FileEntry represents a file or directory in FileQuickMenu.
type FileEntry = target.WorkspaceFile

// FileQuickMenu is a QuickMenu that lists workspace files and folders
// (git and build aware) for @ mentions.
type FileQuickMenu struct {
	Pos        QuickMenuPosition
	RootDir    string
	Query      string
	MaxVisible int
	Entries    []FileEntry
	Index      int
	Scroll     int
	OnSelect   func(entry FileEntry)
	OnCancel   func()
}

// NewFileQuickMenu scans rootDir (skipping hidden/git/build directories)
// and returns a configured FileQuickMenu.
func NewFileQuickMenu(rootDir string, pos QuickMenuPosition) *FileQuickMenu {
	if rootDir == "" {
		rootDir = "."
	}
	return &FileQuickMenu{
		Pos:        pos,
		RootDir:    rootDir,
		MaxVisible: 8,
		Entries:    ScanWorkspaceFiles(rootDir, DefaultIgnoredDirs),
	}
}

func (m *FileQuickMenu) Name() string                { return "file" }
func (m *FileQuickMenu) Position() QuickMenuPosition { return m.Pos }

// ScanWorkspaceFiles delegates to target.ScanWorkspaceFiles.
func ScanWorkspaceFiles(rootDir string, ignoreDirs map[string]bool) []FileEntry {
	return target.ScanWorkspaceFiles(rootDir, ignoreDirs)
}

// Filtered returns entries matching m.Query (case-insensitive substring).
func (m *FileQuickMenu) Filtered() []FileEntry {
	q := strings.ToLower(strings.TrimSpace(m.Query))
	if q == "" {
		return m.Entries
	}
	var out []FileEntry
	for _, e := range m.Entries {
		if strings.Contains(strings.ToLower(e.Path), q) {
			out = append(out, e)
		}
	}
	return out
}

func (m *FileQuickMenu) Render(t Theme, width int) []string {
	filtered := m.Filtered()
	maxVis := m.MaxVisible
	if maxVis <= 0 {
		maxVis = 8
	}
	if m.Index >= len(filtered) {
		m.Index = len(filtered) - 1
	}
	if m.Index < 0 {
		m.Index = 0
	}
	m.Scroll = ScrollToVisible(m.Index, len(filtered), maxVis, m.Scroll)

	header := fmt.Sprintf("  %s@file%s", t.Accent+t.Bold, Reset)
	if m.Query != "" {
		header += fmt.Sprintf("  %s%s%s", t.Dim, m.Query, Reset)
	}
	lines := []string{header}
	if len(filtered) == 0 {
		lines = append(lines, fmt.Sprintf("  %s(no matching files)%s", t.Dim, Reset))
		return lines
	}
	end := m.Scroll + maxVis
	if end > len(filtered) {
		end = len(filtered)
	}
	for i := m.Scroll; i < end; i++ {
		e := filtered[i]
		kind := "file"
		if e.IsDir {
			kind = "dir "
		}
		if i == m.Index {
			lines = append(lines, fmt.Sprintf("  %s>%s %s%s%s  %s%s%s", t.Accent, Reset, t.Dim, kind, Reset, t.Bold, e.Path, Reset))
		} else {
			lines = append(lines, fmt.Sprintf("    %s%s  %s%s", t.Dim, kind, e.Path, Reset))
		}
	}
	lines = append(lines, fmt.Sprintf("  %sEnter/Tab: select · Esc: close%s", t.Dim, Reset))
	return lines
}

func (m *FileQuickMenu) HandleKey(e *tcell.EventKey) (consumed bool, done bool) {
	filtered := m.Filtered()
	switch e.Key() {
	case tcell.KeyEscape:
		if m.OnCancel != nil {
			m.OnCancel()
		}
		return true, true
	case tcell.KeyUp:
		if m.Index > 0 {
			m.Index--
		}
		return true, false
	case tcell.KeyDown:
		if m.Index < len(filtered)-1 {
			m.Index++
		}
		return true, false
	case tcell.KeyEnter, tcell.KeyTab:
		if len(filtered) > 0 && m.Index >= 0 && m.Index < len(filtered) {
			if m.OnSelect != nil {
				m.OnSelect(filtered[m.Index])
			}
		}
		return true, true
	}
	return false, false
}
