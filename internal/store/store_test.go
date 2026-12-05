package store

import (
	"os"
	"testing"
	"time"
)

func TestPutGetHas(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, 1<<20)
	data := []byte("hello world")
	h := Hash(data)
	if ok, err := s.Put(h, data); !ok || err != nil {
		t.Fatalf("Put = %v, %v", ok, err)
	}
	if !s.Has(h) {
		t.Fatal("Has should be true")
	}
	got, err := s.Get(h)
	if err != nil || string(got) != string(data) {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if s.TotalBytes() != int64(len(data)) {
		t.Fatalf("TotalBytes = %d", s.TotalBytes())
	}
	if _, err := os.Stat(s.blobPath(h)); err != nil {
		t.Fatalf("expected disk blob: %v", err)
	}
	if err := s.Close(true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("expected cache dir removal")
	}
}

func TestMemoryFallbackAndCap(t *testing.T) {
	s := New("", 4)
	if ok, _ := s.Put("h1", []byte("abc")); !ok {
		t.Fatal("first put should succeed")
	}
	if ok, _ := s.Put("h2", []byte("de")); ok {
		t.Fatal("second put should exceed the cap")
	}
	if !s.Has("h1") {
		t.Fatal("h1 should be cached")
	}
	s.Disable()
	if s.Has("h1") {
		t.Fatal("disabled store should not report hits")
	}
}

func TestCleanOld(t *testing.T) {
	base := t.TempDir()
	old := base + "/old"
	fresh := base + "/fresh"
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(fresh, 0o700); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	CleanOld(base, 24*time.Hour)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("old session should be removed")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("fresh session should remain")
	}
}
