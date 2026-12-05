package watch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatcherDebouncesAndKeepsWorking(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w, err := Start(ctx, Options{Root: root, Debounce: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(name string) {
		deadline := time.After(5 * time.Second)
		for {
			select {
			case batch, ok := <-w.Events():
				if !ok {
					t.Fatal("watcher closed")
				}
				for _, ev := range batch {
					if ev.Path == name {
						return
					}
				}
			case <-deadline:
				t.Fatalf("no event for %s", name)
			}
		}
	}

	write("a.txt", "one")
	wait("a.txt")
	write("a.txt", "two")
	wait("a.txt")
	write("b.txt", "three")
	wait("b.txt")
}
