package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/diff"
	"github.com/yakupseymen/nowdiff/internal/engine"
)

type fakeReader struct {
	base map[string][]byte
	cur  map[string][]byte
}

func (r fakeReader) BaselineContent(rel string) ([]byte, error) {
	if data, ok := r.base[rel]; ok {
		return data, nil
	}
	return nil, fmt.Errorf("missing baseline %s", rel)
}

func (r fakeReader) CurrentContent(rel string) ([]byte, error) {
	if data, ok := r.cur[rel]; ok {
		return data, nil
	}
	return nil, fmt.Errorf("missing current %s", rel)
}

func TestBuildCompactReducesToHunks(t *testing.T) {
	var a, b strings.Builder
	for i := 1; i <= 1000; i++ {
		line := fmt.Sprintf("line %d\n", i)
		a.WriteString(line)
		if i == 651 {
			b.WriteString("line 651 changed\n")
		} else {
			b.WriteString(line)
		}
	}
	reader := fakeReader{
		base: map[string][]byte{"main.go": []byte(a.String())},
		cur:  map[string][]byte{"main.go": []byte(b.String())},
	}
	changes := []core.Change{{
		Path: "main.go", Status: core.StatusModified,
		BaselineOK: true, CurrentOK: true,
		BaselineHash: "a", CurrentHash: "b",
	}}
	st := buildCompact(reader, changes, 3)
	if len(st.sections) != 1 {
		t.Fatalf("sections = %d", len(st.sections))
	}
	if st.total != 1 {
		t.Fatalf("total = %d", st.total)
	}
	var hunks, diffLines int
	for _, l := range st.lines {
		if l.kind == compactDiff && l.line.Kind == diff.LineHunk {
			hunks++
		}
		if l.kind == compactDiff && l.line.Kind != diff.LineHunk {
			diffLines++
		}
	}
	if hunks != 1 {
		t.Fatalf("hunks = %d", hunks)
	}
	if diffLines != 8 {
		t.Fatalf("diff lines = %d, want 3 context + 2 changed + 3 context", diffLines)
	}
	if st.lines[0].kind != compactCardTop {
		t.Fatalf("first line kind = %v", st.lines[0].kind)
	}
	if st.lines[1].kind != compactHeader || st.lines[2].kind != compactSpacer {
		t.Fatalf("header should be followed by a spacer: %v, %v", st.lines[1].kind, st.lines[2].kind)
	}
	if st.lines[len(st.lines)-1].kind != compactCardEnd {
		t.Fatalf("last line kind = %v", st.lines[len(st.lines)-1].kind)
	}
	if st.truncated {
		t.Fatal("small change should not truncate")
	}

	lines, total := st.render(80, 40, 0, newStyles(false, themeByName("default")))
	if total != len(st.lines) || len(lines) != total {
		t.Fatalf("render total=%d lines=%d want %d", total, len(lines), len(st.lines))
	}
	if !strings.Contains(lines[0], "╭") || !strings.Contains(lines[len(lines)-1], "╰") {
		t.Fatalf("expected card borders, got %q ... %q", lines[0], lines[len(lines)-1])
	}
	if !strings.Contains(lines[1], "1/1") {
		t.Fatalf("header should show 1/1: %q", lines[1])
	}
}

func TestBuildCompactAddedAndBinary(t *testing.T) {
	reader := fakeReader{
		cur: map[string][]byte{
			"new.txt":  []byte("alpha\nbeta\n"),
			"blob.bin": {0x00, 0x01, 0x02},
		},
	}
	changes := []core.Change{
		{Path: "new.txt", Status: core.StatusAdded, CurrentOK: true},
		{Path: "blob.bin", Status: core.StatusModified, Binary: true, CurrentOK: true, Size: 2048},
	}
	st := buildCompact(reader, changes, 3)
	if len(st.sections) != 2 {
		t.Fatalf("sections = %d", len(st.sections))
	}
	var added, notes int
	for _, l := range st.lines {
		if l.kind == compactDiff && l.line.Kind == '+' {
			added++
		}
		if l.kind == compactNote {
			notes++
			if l.section == 1 && !strings.Contains(l.text, "binary") {
				t.Fatalf("binary note = %q", l.text)
			}
		}
	}
	if added != 2 {
		t.Fatalf("added lines = %d", added)
	}
	if notes != 1 {
		t.Fatalf("notes = %d", notes)
	}

	stStyles := newStyles(false, themeByName("default"))
	var blanks int
	for _, l := range st.lines {
		if l.kind == compactBlank {
			blanks++
		}
	}
	if blanks != 1 {
		t.Fatalf("card separators = %d", blanks)
	}
	rendered, _ := st.render(80, 200, 0, stStyles)
	joined := strings.Join(rendered, "\n")
	if !strings.Contains(joined, "1/2") || !strings.Contains(joined, "2/2") {
		t.Fatalf("card counters missing:\n%s", joined)
	}
}

func TestCompactFilterAndSort(t *testing.T) {
	m := &model{
		sortMode: 1,
		view: engine.View{Changes: []core.Change{
			{Path: "b.go", Status: core.StatusAdded},
			{Path: "a.go", Status: core.StatusModified},
			{Path: "skip.txt", Status: core.StatusModified},
		}},
		filter: "a.go",
	}
	got := m.compactChanges()
	if len(got) != 1 || got[0].Path != "a.go" {
		t.Fatalf("filtered = %+v", got)
	}

	m.filter = ""
	m.sortMode = 1
	got = m.compactChanges()
	if len(got) != 3 || got[0].Path != "a.go" || got[2].Path != "b.go" {
		t.Fatalf("sorted = %+v", got)
	}
}
