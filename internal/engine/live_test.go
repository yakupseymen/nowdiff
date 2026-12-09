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

func TestSetWatchSwitch(t *testing.T) {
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

	if got := s.View().WatchMode; got != core.WatchModePolling {
		t.Fatalf("initial watch mode = %s", got)
	}
	if err := s.SetWatch(core.WatchOff); err != nil {
		t.Fatal(err)
	}
	if got := s.View().WatchMode; got != core.WatchModeStopped {
		t.Fatalf("watch off mode = %s", got)
	}
	// Let any in-flight scan from the previous polling loop settle before
	// asserting that a new write is ignored.
	time.Sleep(200 * time.Millisecond)
	writeFile(t, root, "a.txt", "two\n")
	time.Sleep(300 * time.Millisecond)
	if c := s.ChangeFor("a.txt"); c != nil {
		t.Fatalf("change detected while watch is off: %+v", c)
	}

	if err := s.SetWatch(core.WatchPolling); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-deadline:
			t.Fatalf("change not detected after resuming polling; changes=%+v", s.Changes())
		case <-s.Updates():
			if s.ChangeFor("a.txt") != nil {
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
