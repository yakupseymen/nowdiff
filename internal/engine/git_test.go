package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/yakupseymen/nowdiff/internal/core"
)

func gitTestRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q"},
		{"checkout", "-q", "-b", "main"},
		{"config", "user.email", "test@example.com"},
		{"config", "user.name", "Test"},
	} {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return root
}

func gitRun(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func newGitSession(t *testing.T, root string) *Session {
	t.Helper()
	opts := core.DefaultOptions()
	opts.Root = root
	opts.GitMode = true
	opts.NoWatch = true
	opts.CacheDir = t.TempDir()
	opts.KeepCache = true
	s, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestGitModeChanges(t *testing.T) {
	root := gitTestRepo(t)
	writeFile(t, root, "a.txt", "one\ntwo\n")
	writeFile(t, root, "gone.txt", "bye\n")
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-qm", "initial")
	s := newGitSession(t, root)

	writeFile(t, root, "a.txt", "one\nTWO\nthree\n")
	writeFile(t, root, "new.txt", "hello\n")
	if err := os.Remove(filepath.Join(root, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	if err := s.refreshGit(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if v := s.View(); v.Branch != "main" {
		t.Fatalf("View.Branch = %q", v.Branch)
	}

	mod := changeFor(t, s, "a.txt")
	if mod.Status != core.StatusModified || mod.Added != 2 || mod.Deleted != 1 {
		t.Fatalf("mod = %+v", mod)
	}
	add := changeFor(t, s, "new.txt")
	if add.Status != core.StatusAdded || add.Added != 1 {
		t.Fatalf("add = %+v", add)
	}
	del := changeFor(t, s, "gone.txt")
	if del.Status != core.StatusDeleted || del.Deleted != 1 {
		t.Fatalf("del = %+v", del)
	}
	data, err := s.BaselineContent("a.txt")
	if err != nil || string(data) != "one\ntwo\n" {
		t.Fatalf("baseline = %q, %v", data, err)
	}
}

func TestGitModeWorktreeRename(t *testing.T) {
	root := gitTestRepo(t)
	writeFile(t, root, "old.txt", "same\ncontent\n")
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-qm", "initial")
	s := newGitSession(t, root)

	if err := os.Rename(filepath.Join(root, "old.txt"), filepath.Join(root, "new.txt")); err != nil {
		t.Fatal(err)
	}
	if err := s.refreshGit(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	c := changeFor(t, s, "new.txt")
	if c.Status != core.StatusRenamed || c.OldPath != "old.txt" {
		t.Fatalf("rename = %+v", c)
	}
	if c.Added != 0 || c.Deleted != 0 {
		t.Fatalf("rename stats = %+v", c)
	}
	if s.ChangeFor("old.txt") != nil {
		t.Fatal("old path should be folded into the rename")
	}
}

func TestSinceStartBranch(t *testing.T) {
	root := gitTestRepo(t)
	writeFile(t, root, "a.txt", "one\n")
	gitRun(t, root, "add", ".")
	gitRun(t, root, "commit", "-qm", "initial")

	opts := core.DefaultOptions()
	opts.Root = root
	opts.NoWatch = true
	opts.CacheDir = t.TempDir()
	opts.KeepCache = true
	s, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := s.View(); v.Branch != "main" {
		t.Fatalf("since-start View.Branch = %q", v.Branch)
	}
	if v := s.View(); v.GitMode {
		t.Fatal("session should not be in git mode")
	}

	plainRoot := t.TempDir()
	opts.Root = plainRoot
	opts.CacheDir = t.TempDir()
	s2, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s2.Close)
	if err := s2.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if v := s2.View(); v.Branch != "" {
		t.Fatalf("non-repo View.Branch = %q", v.Branch)
	}
}
