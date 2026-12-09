package preview

import (
	"strings"
	"testing"
)

func TestHighlightJSON(t *testing.T) {
	lines := Highlight("data.json", []byte("{\n  \"a\": 1\n}\n"), true, "monokai")
	if len(lines) != 3 {
		t.Fatalf("lines = %d: %#v", len(lines), lines)
	}
	if !strings.Contains(lines[1], "\x1b[38;2;") {
		t.Fatalf("expected truecolor highlight: %q", lines[1])
	}
	if got := Highlight("data.json", []byte("{}"), false, ""); got != nil {
		t.Fatalf("colors off should return nil: %#v", got)
	}
	if got := Highlight("data.json", []byte("{}"), true, "nord"); len(got) != 1 {
		t.Fatalf("expected a nord highlight, got %#v", got)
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

func TestMarkdownStripsTerminalEscapes(t *testing.T) {
	src := []byte("# \x1b]52;c;SGVsbG8=\x07 title\n\n`\x1b[2Jclear`\n")
	lines := Markdown(src)
	joined := strings.Join(lines, "\n")
	if strings.Contains(joined, "\x1b]") {
		t.Fatalf("OSC sequence survived markdown rendering: %q", joined)
	}
	if strings.ContainsRune(joined, '\x07') {
		t.Fatalf("BEL survived markdown rendering: %q", joined)
	}
	if !strings.Contains(joined, "·") {
		t.Fatalf("control characters should be replaced: %q", joined)
	}
}
