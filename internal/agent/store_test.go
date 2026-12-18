package agent

import (
	"testing"
	"time"
)

func TestSessionStoreSaveList(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store, err := NewSessionStore("/tmp/project-a")
	if err != nil {
		t.Fatalf("NewSessionStore: %v", err)
	}

	now := time.Now()
	s1 := &Session{ID: "s1", Name: "First session", TargetDir: "/tmp/project-a", CreatedAt: now.Add(-time.Minute), UpdatedAt: now.Add(-time.Minute)}
	s2 := &Session{ID: "s2", Name: "Second session", TargetDir: "/tmp/project-a", CreatedAt: now, UpdatedAt: now}

	if err := store.Save(s1); err != nil {
		t.Fatalf("Save s1: %v", err)
	}
	if err := store.Save(s2); err != nil {
		t.Fatalf("Save s2: %v", err)
	}

	list, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(list))
	}
	if list[0].ID != "s2" {
		t.Fatalf("expected newest session s2 first, got %s", list[0].ID)
	}
	if list[0].ScratchDir == "" {
		t.Fatalf("expected ScratchDir to be set")
	}
}
