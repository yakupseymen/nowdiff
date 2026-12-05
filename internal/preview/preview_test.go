package preview

import (
	"strings"
	"testing"
)

func TestHighlightJSON(t *testing.T) {
	lines := Highlight("data.json", []byte("{\n  \"a\": 1\n}\n"), true)
	if len(lines) != 3 {
		t.Fatalf("lines = %d: %#v", len(lines), lines)
	}
	if !strings.Contains(lines[1], "\x1b[38;2;") {
		t.Fatalf("expected truecolor highlight: %q", lines[1])
	}
	if got := Highlight("data.json", []byte("{}"), false); got != nil {
		t.Fatalf("colors off should return nil: %#v", got)
	}
}

func TestFormatJSONAndCSV(t *testing.T) {
	out, kind := Format("x.json", []byte(`{"a":1,"b":[2,3]}`))
	if kind != "json" || !strings.Contains(string(out), "\n  \"a\": 1") {
		t.Fatalf("json = %q (%s)", out, kind)
	}
	out, kind = Format("x.csv", []byte("a,bb\n1,2\n"))
	if kind != "csv" {
		t.Fatalf("kind = %s", kind)
	}
	text := string(out)
	if !strings.Contains(text, "a  bb") || !strings.Contains(text, "1  2") {
		t.Fatalf("csv = %q", text)
	}
	if _, kind := Format("x.json", []byte("{bad")); kind != "" {
		t.Fatal("invalid json should not be formatted")
	}
}

func TestMarkdownLinesAlign(t *testing.T) {
	src := []byte("# Title\n\n**bold** and `code`\n- item\n")
	lines := Markdown(src)
	if len(lines) != 4 {
		t.Fatalf("lines = %d: %#v", len(lines), lines)
	}
	if !strings.Contains(lines[0], "38;2;137;180;250") {
		t.Fatalf("heading not styled: %q", lines[0])
	}
	if !strings.Contains(lines[2], "bold") || !strings.Contains(lines[2], "38;2;250;179;135") {
		t.Fatalf("inline not styled: %q", lines[2])
	}
	if !strings.Contains(lines[3], "•") {
		t.Fatalf("list bullet missing: %q", lines[3])
	}
	if _, kind := Format("notes.md", src); kind != "markdown" {
		t.Fatalf("markdown kind = %q", kind)
	}
}
