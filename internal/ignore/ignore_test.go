package ignore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMatcherDefaults(t *testing.T) {
	m := New("/tmp")
	m.AddDefaults()
	cases := []struct {
		path  string
		isDir bool
		want  bool
	}{
		{"node_modules", true, true},
		{"node_modules/pkg/index.js", false, true},
		{"src/app.ts", false, false},
		{"vendor/lib.go", false, true},
		{"logs/app.log", false, true},
		{"app.log", false, true},
		{"docs/readme.md", false, false},
	}
	for _, tc := range cases {
		if got := m.Match(tc.path, tc.isDir); got != tc.want {
			t.Errorf("Match(%q, dir=%v) = %v, want %v", tc.path, tc.isDir, got, tc.want)
		}
	}
}

func TestMatcherNegationAndNested(t *testing.T) {
	m := New("/tmp")
	m.AddDefaults()
	m.Push("", []string{"*.log", "!keep.log", "build/", "!build/keep.txt"})
	if !m.Match("a/x.log", false) {
		t.Fatal("x.log should be ignored")
	}
	if m.Match("a/keep.log", false) {
		t.Fatal("keep.log should be unignored")
	}
	if !m.Match("build/out.bin", false) {
		t.Fatal("build contents should be ignored")
	}
	// A nested ignore file can re-include a file if the directory itself is
	// not ignored. We use an explicit layer to model that.
	m2 := New("/tmp")
	m2.AddDefaults()
	m2.Push("src", []string{"generated/"})
	if !m2.Match("src/generated/x.go", false) {
		t.Fatal("nested generated should be ignored")
	}
	if m2.Match("src/main.go", false) {
		t.Fatal("nested main.go should not be ignored")
	}
}

func TestMatcherPatterns(t *testing.T) {
	m := New("/tmp")
	m.Push("", []string{
		"/root-only",
		"docs/*.md",
		"**/cache",
		"a/**/b",
	})
	cases := []struct {
		path string
		want bool
	}{
		{"root-only", true},
		{"sub/root-only", false},
		{"docs/a.md", true},
		{"docs/sub/a.md", false},
		{"x/cache/y", true},
		{"a/b", true},
		{"a/x/y/b", true},
		{"a/x/y/c", false},
	}
	for _, tc := range cases {
		if got := m.Match(tc.path, false); got != tc.want {
			t.Errorf("Match(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}

func TestLoadDirReadsNowdiffIgnore(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".nowdiffignore"), []byte("*.generated.go\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m := New(dir)
	pop := m.LoadDir(dir, "")
	defer pop()
	if !m.Match("types.generated.go", false) {
		t.Fatal(".nowdiffignore pattern was not applied")
	}
	if m.Match("types.go", false) {
		t.Fatal("unrelated file should not be ignored")
	}
}
