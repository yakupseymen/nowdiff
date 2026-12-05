package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/watch"
)

func newTestSession(t *testing.T, root string) *Session {
	t.Helper()
	opts := core.DefaultOptions()
	opts.Root = root
	opts.NoWatch = true
	opts.CacheDir = t.TempDir()
	opts.KeepCache = true
	s, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func apply(t *testing.T, s *Session, events ...watch.Event) {
	t.Helper()
	s.applyEvents(context.Background(), events)
}

func changeFor(t *testing.T, s *Session, rel string) *core.Change {
	t.Helper()
	c := s.ChangeFor(rel)
	if c == nil {
		t.Fatalf("expected a change for %s", rel)
	}
	return c
}

func TestModifyAndRevert(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "a.txt", "one\ntwo\nthree\n")
	s := newTestSession(t, root)

	writeFile(t, root, "a.txt", "one\nTWO\nthree\nfour\n")
	apply(t, s, watch.Event{Path: "a.txt", Op: watch.OpWrite})

	c := changeFor(t, s, "a.txt")
	if c.Status != core.StatusModified {
		t.Fatalf("status = %c", c.Status)
	}
	if !c.StatsKnown || c.Added != 2 || c.Deleted != 1 {
		t.Fatalf("stats = %+v", c)
	}

	writeFile(t, root, "a.txt", "one\ntwo\nthree\n")
	apply(t, s, watch.Event{Path: "a.txt", Op: watch.OpWrite})
	if c := s.ChangeFor("a.txt"); c != nil {
		t.Fatalf("expected reverted file to drop, got %+v", c)
	}
	v := s.View()
	found := false
	for _, ev := range v.Events {
		if ev.Path == "a.txt" && ev.Note == "reverted" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected reverted event, got %+v", v.Events)
	}
}

func TestAddAndDelete(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "keep.txt", "keep\n")
	writeFile(t, root, "gone.txt", "gone\nbyebye\n")
	s := newTestSession(t, root)

	writeFile(t, root, "new.txt", "hello\nworld\n")
	apply(t, s, watch.Event{Path: "new.txt", Op: watch.OpCreate})
	added := changeFor(t, s, "new.txt")
	if added.Status != core.StatusAdded || added.Added != 2 {
		t.Fatalf("added = %+v", added)
	}

	if err := os.Remove(filepath.Join(root, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	apply(t, s, watch.Event{Path: "gone.txt", Op: watch.OpRemove})
	deleted := changeFor(t, s, "gone.txt")
	if deleted.Status != core.StatusDeleted || deleted.Deleted != 2 {
		t.Fatalf("deleted = %+v", deleted)
	}
	if _, err := os.Stat(filepath.Join(root, "gone.txt")); !os.IsNotExist(err) {
		t.Fatal("deleted file should stay deleted")
	}
}

func TestRenameDetection(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "old.txt", "same\ncontent\n")
	s := newTestSession(t, root)

	if err := os.Rename(filepath.Join(root, "old.txt"), filepath.Join(root, "new.txt")); err != nil {
		t.Fatal(err)
	}
	apply(t, s,
		watch.Event{Path: "old.txt", Op: watch.OpRemove},
		watch.Event{Path: "new.txt", Op: watch.OpCreate},
	)

	c := changeFor(t, s, "new.txt")
	if c.Status != core.StatusRenamed {
		t.Fatalf("status = %c (%+v)", c.Status, c)
	}
	if c.OldPath != "old.txt" {
		t.Fatalf("old path = %q", c.OldPath)
	}
	if c.Added != 0 || c.Deleted != 0 {
		t.Fatalf("expected no line changes, got %+v", c)
	}
	if s.ChangeFor("old.txt") != nil {
		t.Fatal("old path should be folded into the rename")
	}
}

func TestResetBaseline(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "a.txt", "one\n")
	s := newTestSession(t, root)

	writeFile(t, root, "a.txt", "two\n")
	apply(t, s, watch.Event{Path: "a.txt", Op: watch.OpWrite})
	if s.ChangeFor("a.txt") == nil {
		t.Fatal("expected change before reset")
	}
	if err := s.Reset(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.ChangeFor("a.txt") != nil {
		t.Fatal("expected no change after reset")
	}
	data, err := s.BaselineContent("a.txt")
	if err != nil {
		t.Fatalf("baseline content: %v", err)
	}
	if string(data) != "two\n" {
		t.Fatalf("baseline content = %q", data)
	}
}

func TestGitModeRejectsReset(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "a.txt", "one\n")
	s := newTestSession(t, root)
	s.opts.GitMode = true
	if err := s.Reset(context.Background()); err == nil {
		t.Fatal("expected reset error in git mode")
	}
}
