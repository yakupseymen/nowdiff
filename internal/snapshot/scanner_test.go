package snapshot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/store"
)

func write(t *testing.T, root, rel string, data []byte) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(abs, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func newScanner(root, cacheDir string) *Scanner {
	st := store.New(cacheDir, 16<<20)
	return New(Options{
		Root:           root,
		MaxContentSize: 1 << 20,
		MaxHashSize:    8 << 20,
		Store:          st,
		Workers:        2,
	})
}

func TestScanIgnoresAndCaches(t *testing.T) {
	root := t.TempDir()
	write(t, root, ".gitignore", []byte("*.log\nignored/\n"))
	write(t, root, "x.log", []byte("ignored\n"))
	write(t, root, "ignored/y.txt", []byte("ignored\n"))
	write(t, root, "node_modules/m.js", []byte("ignored\n"))
	write(t, root, "a.txt", []byte("hello\nworld\n"))
	write(t, root, "sub/.gitignore", []byte("*.skipme\n"))
	write(t, root, "sub/z.skipme", []byte("ignored\n"))
	write(t, root, "sub/keep.go", []byte("package sub\n"))
	write(t, root, "bin.dat", []byte{0, 1, 2, 3, 0})

	sc := newScanner(root, t.TempDir())
	files, _, err := sc.Scan(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"a.txt", "sub/keep.go", "bin.dat"} {
		if _, ok := files[want]; !ok {
			t.Fatalf("missing %s in %v", want, keys(files))
		}
	}
	for _, unwanted := range []string{"x.log", "ignored/y.txt", "node_modules/m.js", "sub/z.skipme"} {
		if _, ok := files[unwanted]; ok {
			t.Fatalf("unexpected %s", unwanted)
		}
	}
	if !files["bin.dat"].Binary {
		t.Fatal("bin.dat should be binary")
	}
	a := files["a.txt"]
	if !a.ContentCached || !a.HashKnown {
		t.Fatalf("a.txt not cached/hashed: %+v", a)
	}
	data, err := sc.opts.Store.Get(a.Hash)
	if err != nil || string(data) != "hello\nworld\n" {
		t.Fatalf("cached content = %q, %v", data, err)
	}

	prev := files
	files, _, err = sc.Scan(context.Background(), prev)
	if err != nil {
		t.Fatal(err)
	}
	if files["a.txt"] != prev["a.txt"] {
		t.Fatal("expected unchanged file state to be reused")
	}

	write(t, root, "a.txt", []byte("hello\nWORLD\n"))
	files, _, err = sc.Scan(context.Background(), prev)
	if err != nil {
		t.Fatal(err)
	}
	if files["a.txt"].Hash == prev["a.txt"].Hash {
		t.Fatal("hash should change")
	}
}

func TestMatchPathAndScanDir(t *testing.T) {
	root := t.TempDir()
	write(t, root, "sub/.gitignore", []byte("*.skipme\n"))
	write(t, root, "sub/z.skipme", []byte("ignored\n"))
	write(t, root, "sub/keep.go", []byte("package sub\n"))
	write(t, root, "top.skipme", []byte("kept\n"))

	sc := newScanner(root, t.TempDir())
	if !sc.MatchPath("sub/z.skipme", false) {
		t.Fatal("nested ignore rule should match")
	}
	if sc.MatchPath("sub/keep.go", false) {
		t.Fatal("keep.go should not be ignored")
	}
	if sc.MatchPath("top.skipme", false) {
		t.Fatal("root *.skipme rule leaked into the subdirectory")
	}

	files, _, err := sc.ScanDir(context.Background(), "sub", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["sub/keep.go"]; !ok {
		t.Fatalf("missing keep.go: %v", keys(files))
	}
	if _, ok := files["sub/z.skipme"]; ok {
		t.Fatal("z.skipme should be ignored")
	}
}

func TestLargeFileHashedButNotCached(t *testing.T) {
	root := t.TempDir()
	big := strings.Repeat("x", 2<<20)
	write(t, root, "big.txt", []byte(big))
	sc := New(Options{
		Root:           root,
		MaxContentSize: 1024,
		MaxHashSize:    8 << 20,
		Store:          store.New(t.TempDir(), 32<<20),
		Workers:        1,
	})
	files, _, err := sc.Scan(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	st := files["big.txt"]
	if st == nil {
		t.Fatal("missing big.txt")
	}
	if !st.HashKnown || st.ContentCached {
		t.Fatalf("large file flags: %+v", st)
	}
}

func keys(m map[string]*core.FileState) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
