package sanitize

import (
	"strings"
	"testing"
)

func TestTextRemovesEscapes(t *testing.T) {
	cases := []string{
		"a\x1b]52;c;SGVsbG8=\x07b",
		"x\x1b[2Jy",
		"tab\there",
		"line\nbreak",
		"del\x7fchar",
		"c1\u009b31m",
	}
	for _, in := range cases {
		got := Text(in)
		if strings.ContainsAny(got, "\x1b\x07\x00\x7f") {
			t.Fatalf("Text(%q) kept a control character: %q", in, got)
		}
		for _, r := range got {
			if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
				t.Fatalf("Text(%q) kept %U", in, r)
			}
		}
	}
	if got := Text("a\x1bb"); got != "a·b" {
		t.Fatalf("Text replacement = %q", got)
	}
}

func TestLineExpandsTabs(t *testing.T) {
	got := Line("\tx\x1b[31mred")
	if !strings.HasPrefix(got, "    ") {
		t.Fatalf("Line did not expand tab: %q", got)
	}
	if strings.ContainsRune(got, '\x1b') {
		t.Fatalf("Line kept escape: %q", got)
	}
}

func TestMultilineKeepsLayout(t *testing.T) {
	got := Multiline("a\n\tb\x1b]0;x\x07")
	if !strings.Contains(got, "\n\t") {
		t.Fatalf("Multiline removed newline or tab: %q", got)
	}
	if strings.ContainsRune(got, '\x1b') || strings.ContainsRune(got, '\x07') {
		t.Fatalf("Multiline kept escape: %q", got)
	}
}

func TestPlainTextUnchanged(t *testing.T) {
	in := "src/ğüşiöç — file.go"
	if got := Text(in); got != in {
		t.Fatalf("Text changed plain input: %q", got)
	}
}
