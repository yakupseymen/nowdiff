package engine

import (
	"context"
	"testing"
	"time"

	"github.com/yakupseymen/nowdiff/internal/core"
)

func TestLivePolling(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "a.txt", "one\n")
	opts := core.DefaultOptions()
	opts.Root = root
	opts.Poll = true
	opts.PollInterval = 50 * time.Millisecond
	opts.CacheDir = t.TempDir()
	opts.KeepCache = true
	s, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	writeFile(t, root, "a.txt", "two\nthree\n")
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-deadline:
			t.Fatalf("no change detected; changes=%+v", s.Changes())
		case <-s.Updates():
			if c := s.ChangeFor("a.txt"); c != nil {
				if c.Status != core.StatusModified {
					t.Fatalf("status = %c", c.Status)
				}
				return
			}
		}
	}
}

func TestLiveFSNotify(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "a.txt", "one\n")
	opts := core.DefaultOptions()
	opts.Root = root
	opts.CacheDir = t.TempDir()
	opts.KeepCache = true
	s, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	writeFile(t, root, "a.txt", "two\nthree\n")
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-deadline:
			t.Fatalf("no change detected; changes=%+v", s.Changes())
		case <-s.Updates():
			if c := s.ChangeFor("a.txt"); c != nil {
				return
			}
		}
	}
}
