package gitmode

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/yakupseymen/nowdiff/internal/core"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func initRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	git(t, root, "init", "-q")
	git(t, root, "checkout", "-q", "-b", "main")
	git(t, root, "config", "user.email", "test@example.com")
	git(t, root, "config", "user.name", "Test")
	return root
}

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStatusShowAndList(t *testing.T) {
	root := initRepo(t)
	write(t, root, "keep.txt", "keep\n")
	write(t, root, "mod.txt", "one\ntwo\n")
	write(t, root, "gone.txt", "gone\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-qm", "initial")

	write(t, root, "mod.txt", "one\nTWO\n")
	write(t, root, "new.txt", "new\n")
	if err := os.Remove(filepath.Join(root, "gone.txt")); err != nil {
		t.Fatal(err)
	}

	c, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byPath := map[string]Change{}
	for _, ch := range changes {
		byPath[ch.Path] = ch
	}
	if byPath["mod.txt"].Status != core.StatusModified {
		t.Fatalf("mod status = %c", byPath["mod.txt"].Status)
	}
	if byPath["new.txt"].Status != core.StatusAdded || !byPath["new.txt"].Untracked {
		t.Fatalf("new status = %+v", byPath["new.txt"])
	}
	if byPath["gone.txt"].Status != core.StatusDeleted {
		t.Fatalf("gone status = %+v", byPath["gone.txt"])
	}

	head, err := c.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if head.Short == "" || head.Subject != "initial" {
		t.Fatalf("head = %+v", head)
	}
	if head.Branch != "main" {
		t.Fatalf("branch = %q", head.Branch)
	}
	if branch := c.Branch(context.Background()); branch != "main" {
		t.Fatalf("Branch() = %q", branch)
	}
	data, err := c.Show(context.Background(), "mod.txt")
	if err != nil || string(data) != "one\ntwo\n" {
		t.Fatalf("show = %q, %v", data, err)
	}
	files, err := c.ListFiles(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range files {
		seen[f] = true
	}
	if !seen["new.txt"] || !seen["mod.txt"] {
		t.Fatalf("files = %v", files)
	}
}

func TestRename(t *testing.T) {
	root := initRepo(t)
	write(t, root, "old.txt", "same\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-qm", "initial")
	if err := os.Rename(filepath.Join(root, "old.txt"), filepath.Join(root, "new.txt")); err != nil {
		t.Fatal(err)
	}
	git(t, root, "add", "-A")
	c, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 {
		t.Fatalf("changes = %+v", changes)
	}
	ch := changes[0]
	if ch.Status != core.StatusRenamed || ch.Path != "new.txt" || ch.OldPath != "old.txt" {
		t.Fatalf("rename = %+v", ch)
	}
}

func TestSubdirectoryPaths(t *testing.T) {
	root := initRepo(t)
	write(t, root, "sub/a.txt", "one\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-qm", "initial")
	write(t, root, "sub/a.txt", "two\n")

	c, err := New(filepath.Join(root, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	changes, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Path != "a.txt" {
		t.Fatalf("changes = %+v", changes)
	}
	data, err := c.Show(context.Background(), "a.txt")
	if err != nil || string(data) != "one\n" {
		t.Fatalf("show = %q, %v", data, err)
	}
}

func TestUnbornBranch(t *testing.T) {
	root := initRepo(t)
	c, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	if branch := c.Branch(context.Background()); branch != "main" {
		t.Fatalf("unborn Branch() = %q, want main", branch)
	}
}

func TestDetachedBranch(t *testing.T) {
	root := initRepo(t)
	write(t, root, "a.txt", "one\n")
	git(t, root, "add", ".")
	git(t, root, "commit", "-qm", "initial")
	git(t, root, "checkout", "-q", "--detach")
	c, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	if branch := c.Branch(context.Background()); branch != "" {
		t.Fatalf("detached Branch() = %q, want empty", branch)
	}
	head, err := c.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if head.Branch != "" {
		t.Fatalf("detached Head.Branch = %q", head.Branch)
	}
}

func TestNotARepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := New(t.TempDir()); err == nil {
		t.Fatal("expected ErrNotRepo")
	}
}
