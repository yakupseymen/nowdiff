package diff

import (
	"fmt"
	"strings"
	"testing"
)

func TestHunksKeepsOnlyChangedRegions(t *testing.T) {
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
	lines := Unified([]byte(a.String()), []byte(b.String()))
	got := Hunks(lines, 3)
	if len(got) == 0 {
		t.Fatal("no hunks")
	}
	if got[0].Kind != LineHunk {
		t.Fatalf("first line kind = %c", got[0].Kind)
	}
	if got[0].Text != "@@ -648,7 +648,7 @@" {
		t.Fatalf("header = %q", got[0].Text)
	}
	var changed int
	for _, l := range got {
		if l.Kind == '+' || l.Kind == '-' {
			changed++
		}
		if l.Kind == ' ' && (l.NewNo < 648 || l.NewNo > 654) {
			t.Fatalf("context line outside the hunk: %+v", l)
		}
	}
	if changed != 2 {
		t.Fatalf("changed lines = %d", changed)
	}
}

func TestHunksMergesOverlappingContext(t *testing.T) {
	lines := []Line{
		{Kind: ' ', Text: "a", OldNo: 1, NewNo: 1},
		{Kind: '-', Text: "b", OldNo: 2},
		{Kind: '+', Text: "B", NewNo: 2},
		{Kind: ' ', Text: "c", OldNo: 3, NewNo: 3},
		{Kind: '-', Text: "d", OldNo: 4},
		{Kind: '+', Text: "D", NewNo: 4},
		{Kind: ' ', Text: "e", OldNo: 5, NewNo: 5},
	}
	got := Hunks(lines, 1)
	if len(got) != 1+len(lines) {
		t.Fatalf("expected one merged hunk, got %d lines: %+v", len(got), got)
	}
}

func TestHunksInsertionAtStart(t *testing.T) {
	lines := []Line{
		{Kind: '+', Text: "new", NewNo: 1},
		{Kind: ' ', Text: "old", OldNo: 1, NewNo: 2},
	}
	got := Hunks(lines, 0)
	if len(got) != 2 {
		t.Fatalf("lines = %d: %+v", len(got), got)
	}
	if got[0].Text != "@@ -0,0 +1,1 @@" {
		t.Fatalf("header = %q", got[0].Text)
	}
}

func TestHunksInsertsGapMarker(t *testing.T) {
	lines := make([]Line, 0, 40)
	for i := 1; i <= 20; i++ {
		lines = append(lines, Line{Kind: ' ', Text: "same", OldNo: i, NewNo: i})
	}
	lines[1].Kind = '-'
	lines[18].Kind = '+'
	got := Hunks(lines, 1)
	var gaps []string
	for _, l := range got {
		if l.Kind == LineGap {
			gaps = append(gaps, l.Text)
		}
	}
	if len(gaps) != 1 {
		t.Fatalf("gaps = %v in %+v", gaps, got)
	}
	if !strings.Contains(gaps[0], "14 unchanged lines") {
		t.Fatalf("gap text = %q", gaps[0])
	}
}

func TestHunksNoChanges(t *testing.T) {
	if got := Hunks([]Line{{Kind: ' ', Text: "a", OldNo: 1, NewNo: 1}}, 3); got != nil {
		t.Fatalf("got %+v", got)
	}
}
