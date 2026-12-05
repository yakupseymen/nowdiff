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

func TestSnapshotEventBranch(t *testing.T) {
	ev := snapshotEvent(engine.View{Root: "/x", Branch: "main", BaselineLabel: "started 12:00:00"})
	if ev.Branch != "main" || ev.Root != "/x" {
		t.Fatalf("snapshot = %+v", ev)
	}
}

func TestSnapshotHeaderBranch(t *testing.T) {
	var buf bytes.Buffer
	writeSnapshot(&buf, nil, engine.View{
		Root:          "/x",
		Branch:        "main",
		BaselineLabel: "started 12:00:00",
	}, Options{})
	want := "nowdiff  /x [main]  (started 12:00:00)"
	if !strings.HasPrefix(buf.String(), want) {
		t.Fatalf("header = %q, want prefix %q", buf.String(), want)
	}

	buf.Reset()
	writeSnapshot(&buf, nil, engine.View{
		Root:          "/x",
		BaselineLabel: "started 12:00:00",
	}, Options{})
	if !strings.HasPrefix(buf.String(), "nowdiff  /x  (started 12:00:00)") {
		t.Fatalf("non-repo header = %q", buf.String())
	}
}

func TestRenderTreeStripsTerminalEscapes(t *testing.T) {
	changes := []core.Change{
		{Path: "evil\x1b]52;c;SGVsbG8=\x07/file.go", Status: core.StatusModified},
		{Path: "renamed.go", OldPath: "old\x1b[2J.go", Status: core.StatusRenamed},
	}
	joined := strings.Join(RenderTree(BuildTree(changes), false), "\n")
	if strings.ContainsRune(joined, '\x1b') || strings.ContainsRune(joined, '\x07') {
		t.Fatalf("tree leaked a control character: %q", joined)
	}
	if !strings.Contains(joined, "·") {
		t.Fatalf("tree should show sanitized names: %q", joined)
	}
}

func TestFormatChangeStripsTerminalEscapes(t *testing.T) {
	line := formatChange(core.Change{
		Path:    "file\x1b]0;title\x07.go",
		OldPath: "old\x1b[2J.go",
		Status:  core.StatusRenamed,
	}, false)
	if strings.ContainsRune(line, '\x1b') || strings.ContainsRune(line, '\x07') {
		t.Fatalf("change line leaked a control character: %q", line)
	}
}

func TestSnapshotHeaderStripsTerminalEscapes(t *testing.T) {
	var buf bytes.Buffer
	writeSnapshot(&buf, nil, engine.View{
		Root:          "/tmp/\x1b]2;owned\x07",
		Branch:        "main\x1b[2J",
		BaselineLabel: "started\x1b]52;c;x\x07",
		Warnings:      []string{"cannot read \x1b]0;x\x07: permission denied"},
	}, Options{})
	out := buf.String()
	if strings.ContainsRune(out, '\x1b') || strings.ContainsRune(out, '\x07') {
		t.Fatalf("snapshot leaked a control character: %q", out)
	}
}
