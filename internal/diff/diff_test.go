package diff

import "testing"

func TestStats(t *testing.T) {
	a := []byte("one\ntwo\nthree\n")
	b := []byte("one\nTWO\nthree\nfour\n")
	added, deleted, known := Stats(a, b, 0, 0)
	if !known {
		t.Fatal("expected known")
	}
	if added != 2 || deleted != 1 {
		t.Fatalf("added=%d deleted=%d", added, deleted)
	}
}

func TestUnifiedAndSideBySide(t *testing.T) {
	a := []byte("a\nb\nc\n")
	b := []byte("a\nB\nc\nd\n")
	u := Unified(a, b)
	if len(u) == 0 {
		t.Fatal("empty unified")
	}
	rows := SideBySide(a, b)
	if len(rows) == 0 {
		t.Fatal("empty side by side")
	}
}

func TestLineCount(t *testing.T) {
	if got := LineCount([]byte("")); got != 0 {
		t.Fatalf("empty = %d", got)
	}
	if got := LineCount([]byte("a")); got != 1 {
		t.Fatalf("a = %d", got)
	}
	if got := LineCount([]byte("a\n")); got != 1 {
		t.Fatalf("a nl = %d", got)
	}
	if got := LineCount([]byte("a\nb")); got != 2 {
		t.Fatalf("a b = %d", got)
	}
}
