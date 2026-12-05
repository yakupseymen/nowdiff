package plain

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/engine"
)

func TestBuildTreeCountsAndRender(t *testing.T) {
	changes := []core.Change{
		{Path: "a.go", Status: core.StatusModified, Added: 2, Deleted: 1, StatsKnown: true},
		{Path: "dir/b.go", Status: core.StatusAdded, Added: 3, StatsKnown: true},
		{Path: "dir/deep/c.go", Status: core.StatusDeleted, Deleted: 4, StatsKnown: true},
		{Path: "renamed.go", OldPath: "old.go", Status: core.StatusRenamed, StatsKnown: true},
	}
	root := BuildTree(changes)
	if root.Count != 4 {
		t.Fatalf("count = %d", root.Count)
	}
	lines := RenderTree(root, false)
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"a.go", "dir/ (2)", "b.go", "deep/ (1)", "c.go", "renamed.go", "from old.go"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in:\n%s", want, joined)
		}
	}
}

func TestRunOnce(t *testing.T) {
	root := t.TempDir()
	sess, err := engine.New(core.Options{
		Root:      root,
		NoWatch:   true,
		CacheDir:  t.TempDir(),
		KeepCache: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := Run(context.Background(), sess, &buf, Options{Once: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "no changes yet") {
		t.Fatalf("output = %q", buf.String())
	}
}
