package watch

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

type Op int

const (
	OpWrite Op = iota
	OpCreate
	OpRemove
	OpRename
	OpChmod
)

type Event struct {
	Path  string
	Op    Op
	IsDir bool
}

var ErrLimit = errors.New("watcher limit reached")

type Options struct {
	Root     string
	Debounce time.Duration
	Filter   func(rel string, isDir bool) bool
	MaxDirs  int
}

type Watcher struct {
	opts    Options
	fsw     *fsnotify.Watcher
	events  chan []Event
	errors  chan error
	done    chan struct{}
	closeMu sync.Once
	wg      sync.WaitGroup
}

func Start(ctx context.Context, opts Options) (*Watcher, error) {
	if opts.Debounce <= 0 {
		opts.Debounce = 180 * time.Millisecond
	}
	if opts.MaxDirs <= 0 {
		opts.MaxDirs = 20000
	}
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, ErrLimit
	}
	w := &Watcher{
		opts:   opts,
		fsw:    fsw,
		events: make(chan []Event, 16),
		errors: make(chan error, 4),
		done:   make(chan struct{}),
	}
	dirs := 0
	err = filepath.WalkDir(opts.Root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if p != opts.Root {
			rel, err := filepath.Rel(opts.Root, p)
			if err != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			if opts.Filter != nil && opts.Filter(rel, true) {
				return filepath.SkipDir
			}
		}
		dirs++
		if dirs > opts.MaxDirs {
			return ErrLimit
		}
		if err := fsw.Add(p); err != nil {
			return ErrLimit
		}
		return nil
	})
	if err != nil {
		fsw.Close()
		return nil, err
	}
	w.wg.Add(1)
	go w.loop(ctx)
	return w, nil
}

func (w *Watcher) Events() <-chan []Event { return w.events }
func (w *Watcher) Errors() <-chan error   { return w.errors }

func (w *Watcher) Close() {
	w.closeMu.Do(func() {
		close(w.done)
		_ = w.fsw.Close()
		w.wg.Wait()
		close(w.events)
	})
}

func (w *Watcher) loop(ctx context.Context) {
	defer w.wg.Done()
	pending := make(map[string]Event)
	var timer *time.Timer
	var timerC <-chan time.Time
	firstEvent := time.Time{}
	flush := func() {
		if len(pending) == 0 {
			return
		}
		batch := make([]Event, 0, len(pending))
		for _, ev := range pending {
			batch = append(batch, ev)
		}
		pending = make(map[string]Event)
		firstEvent = time.Time{}
		select {
		case w.events <- batch:
		case <-w.done:
		case <-ctx.Done():
		}
	}
	schedule := func() {
		if timer == nil {
			timer = time.NewTimer(w.opts.Debounce)
		} else {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(w.opts.Debounce)
		}
		timerC = timer.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.done:
			return
		case err, ok := <-w.fsw.Errors:
			if !ok {
				return
			}
			select {
			case w.errors <- err:
			default:
			}
		case ev, ok := <-w.fsw.Events:
			if !ok {
				return
			}
			rel, err := filepath.Rel(w.opts.Root, ev.Name)
			if err != nil {
				continue
			}
			rel = filepath.ToSlash(rel)
			if rel == "." || strings.HasPrefix(rel, "../") {
				continue
			}
			isDir := false
			if info, err := os.Stat(ev.Name); err == nil {
				isDir = info.IsDir()
			}
			if w.opts.Filter != nil && w.opts.Filter(rel, isDir) {
				continue
			}
			op := OpWrite
			switch {
			case ev.Op&fsnotify.Create != 0:
				op = OpCreate
			case ev.Op&fsnotify.Remove != 0:
				op = OpRemove
			case ev.Op&fsnotify.Rename != 0:
				op = OpRename
			case ev.Op&fsnotify.Chmod != 0:
				op = OpChmod
			}
			if isDir && (op == OpCreate || op == OpRename) {
				w.addTree(ev.Name)
			}
			key := rel
			if old, ok := pending[key]; ok {
				// Keep a remove over a write, and a create over a chmod.
				if old.Op == OpRemove || op == OpRemove {
					op = OpRemove
				}
			}
			pending[key] = Event{Path: rel, Op: op, IsDir: isDir}
			if firstEvent.IsZero() {
				firstEvent = time.Now()
			}
			schedule()
		case <-timerC:
			flush()
			timerC = nil
		}
		if !firstEvent.IsZero() && time.Since(firstEvent) > time.Second {
			flush()
			if timer != nil && !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timerC = nil
		}
	}
}

func (w *Watcher) addTree(root string) {
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(w.opts.Root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if rel != "." && w.opts.Filter != nil && w.opts.Filter(rel, true) {
			return filepath.SkipDir
		}
		_ = w.fsw.Add(p)
		return nil
	})
}

// DefaultDirFilter is a lightweight filter for watch registration. It only
// uses the well-known heavy directories; the engine still applies the full
// ignore rules to every event.
func DefaultDirFilter(rel string, isDir bool) bool {
	if !isDir {
		return false
	}
	base := path.Base(rel)
	switch base {
	case ".git", ".svn", ".hg", "node_modules", "bower_components", "vendor", ".cache", ".next", ".nuxt", ".turbo", "__pycache__", "coverage":
		return true
	}
	return false
}
