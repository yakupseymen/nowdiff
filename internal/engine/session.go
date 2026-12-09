package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/gitmode"
	"github.com/yakupseymen/nowdiff/internal/ignore"
	"github.com/yakupseymen/nowdiff/internal/snapshot"
	"github.com/yakupseymen/nowdiff/internal/store"
	"github.com/yakupseymen/nowdiff/internal/watch"
)

type Session struct {
	opts    core.Options
	root    string
	store   *store.Store
	scanner *snapshot.Scanner
	git     *gitmode.Client
	gitInfo *gitmode.Client
	head    *gitmode.Head
	branch  string
	cacheID string

	mu         sync.RWMutex
	baseline   map[string]*core.FileState
	current    map[string]*core.FileState
	changes    map[string]*core.Change
	events     []core.Event
	startedAt  time.Time
	watchMode  core.WatchMode
	scanning   bool
	progress   core.ScanProgress
	warnings   []string
	errText    string
	ready      bool
	gitFiles   map[string]struct{}
	rootFilter *ignore.Matcher

	updates     chan struct{}
	ctx         context.Context
	cancel      context.CancelFunc
	readyCh     chan struct{}
	eventCh     chan []watch.Event
	opMu        sync.Mutex
	started     bool
	watchMu     sync.Mutex
	watchGen    int
	watchCancel context.CancelFunc
	pollCancel  context.CancelFunc
	watcher     *watch.Watcher
	polling     bool
	pollEvery   time.Duration
	resync      bool
	closeOnce   sync.Once
	closed      chan struct{}
}

func New(opts core.Options) (*Session, error) {
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", root)
	}
	opts.Root = root
	if opts.PollInterval <= 0 {
		opts.PollInterval = time.Second
	}
	if opts.Debounce <= 0 {
		opts.Debounce = 180 * time.Millisecond
	}
	if opts.MaxContentSize <= 0 {
		opts.MaxContentSize = 2 << 20
	}
	if opts.MaxHashSize <= 0 {
		opts.MaxHashSize = 64 << 20
	}
	if opts.CacheMaxSize <= 0 {
		opts.CacheMaxSize = 2 << 30
	}
	if opts.MaxDiffLines <= 0 {
		opts.MaxDiffLines = 20000
	}
	if opts.MaxDiffBytes <= 0 {
		opts.MaxDiffBytes = 8 << 20
	}

	s := &Session{
		opts:      opts,
		root:      root,
		updates:   make(chan struct{}, 1),
		closed:    make(chan struct{}),
		eventCh:   make(chan []watch.Event, 2048),
		pollEvery: opts.PollInterval,
	}

	base := opts.CacheDir
	if base == "" {
		if dir, err := os.UserCacheDir(); err == nil {
			base = filepath.Join(dir, "nowdiff")
		}
	}
	if base != "" {
		store.CleanOld(base, 7*24*time.Hour)
	}
	if opts.NoContentCache {
		s.store = store.New("", opts.CacheMaxSize)
		s.store.Disable()
	} else {
		dir, err := store.SessionDir(base)
		if err != nil {
			s.store = store.New("", opts.CacheMaxSize)
		} else {
			s.cacheID = dir
			s.store = store.New(dir, opts.CacheMaxSize)
		}
	}

	s.scanner = snapshot.New(snapshot.Options{
		Root:             root,
		IgnorePatterns:   opts.IgnorePatterns,
		NoDefaultIgnores: opts.NoDefaultIgnores,
		MaxContentSize:   opts.MaxContentSize,
		MaxHashSize:      opts.MaxHashSize,
		NoContentCache:   opts.NoContentCache,
		Store:            s.store,
		OnProgress: func(p core.ScanProgress) {
			s.mu.Lock()
			s.progress = p
			s.mu.Unlock()
			s.notify()
		},
	})

	s.rootFilter = ignore.New(root)
	if !opts.NoDefaultIgnores {
		s.rootFilter.AddDefaults()
	}
	s.rootFilter.AddCLI(opts.IgnorePatterns)
	pop := s.rootFilter.LoadDir(root, "")
	_ = pop // root rules stay for the lifetime of the session

	if opts.GitMode {
		client, err := gitmode.New(root)
		if err != nil {
			return nil, fmt.Errorf("--git: %w", err)
		}
		s.git = client
	} else if client, err := gitmode.New(root); err == nil {
		// Best-effort branch display outside --git mode. Ignore errors for
		// directories that are not git repositories.
		s.gitInfo = client
	}
	return s, nil
}

func (s *Session) Root() string        { return s.root }
func (s *Session) GitMode() bool       { return s.opts.GitMode }
func (s *Session) GitAvailable() bool  { return s.git != nil || s.gitInfo != nil }
func (s *Session) Store() *store.Store { return s.store }

// Start performs the initial scan and starts watching. It blocks until the
// baseline is ready.
func (s *Session) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return errors.New("session already started")
	}
	s.started = true
	s.scanning = true
	s.watchMode = core.WatchModeStarting
	s.mu.Unlock()
	s.notify()

	s.ctx, s.cancel = context.WithCancel(ctx)
	s.readyCh = make(chan struct{})

	if s.opts.GitMode {
		return s.startGit()
	}

	if s.gitInfo != nil {
		s.refreshBranch(s.ctx)
		go s.branchLoop()
	}
	go s.applyLoop()
	if !s.opts.NoWatch {
		if s.opts.Poll {
			s.startWatch(core.WatchPolling)
		} else {
			s.startWatch(core.WatchFSNotify)
		}
	} else {
		s.setWatchMode(core.WatchModeStopped)
	}

	if err := s.scanBaseline(s.ctx, false); err != nil {
		s.setErr(err)
		close(s.readyCh)
		return err
	}
	close(s.readyCh)
	s.mu.Lock()
	s.ready = true
	s.scanning = false
	s.mu.Unlock()
	s.notify()
	return nil
}

func (s *Session) scanBaseline(ctx context.Context, reset bool) error {
	s.mu.Lock()
	s.scanning = true
	s.progress = core.ScanProgress{}
	start := time.Now()
	prev := s.current
	s.mu.Unlock()
	s.notify()

	files, warnings, err := s.scanner.Scan(ctx, prev)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.baseline = files
	s.current = cloneStates(files)
	s.changes = make(map[string]*core.Change)
	s.startedAt = start
	s.scanning = false
	s.progress = core.ScanProgress{Done: true, Scanned: len(files)}
	if len(warnings) > 0 {
		s.warnings = append(s.warnings, warnings...)
		if len(s.warnings) > 20 {
			s.warnings = s.warnings[len(s.warnings)-20:]
		}
	}
	if reset {
		s.events = append(s.events, core.Event{Time: time.Now(), Note: "baseline reset"})
	}
	s.mu.Unlock()
	s.notify()
	return nil
}

func (s *Session) applyLoop() {
	<-s.readyCh
	for {
		select {
		case evs := <-s.eventCh:
			if evs == nil {
				if s.takeResync() {
					s.fullScan(resyncReason)
				}
				continue
			}
			s.applyEvents(s.ctx, evs)
		case <-s.ctx.Done():
			return
		}
	}
}

// startWatch installs the requested change source without resetting the
// baseline. It is used by Start and by the settings overlay.
func (s *Session) startWatch(pref core.WatchPreference) {
	s.watchMu.Lock()
	s.watchGen++
	gen := s.watchGen
	s.watchMu.Unlock()

	switch pref {
	case core.WatchOff:
		s.opts.NoWatch = true
		s.opts.Poll = false
		s.setWatchMode(core.WatchModeStopped)
	case core.WatchPolling:
		s.opts.NoWatch = false
		s.opts.Poll = true
		s.startPolling(gen)
	default:
		s.opts.NoWatch = false
		s.opts.Poll = false
		s.startFSNotify(gen)
	}
}

// SetWatch switches the filesystem watcher at runtime. The baseline and the
// current change set are preserved.
func (s *Session) SetWatch(pref core.WatchPreference) error {
	if s.opts.GitMode {
		return errors.New("watch mode is managed by git mode")
	}
	switch pref {
	case core.WatchFSNotify, core.WatchPolling, core.WatchOff:
	default:
		pref = core.WatchFSNotify
	}

	s.watchMu.Lock()
	s.watchGen++
	gen := s.watchGen
	w := s.watcher
	s.watcher = nil
	watchCancel := s.watchCancel
	s.watchCancel = nil
	pollCancel := s.pollCancel
	s.pollCancel = nil
	s.polling = false
	s.opts.NoWatch = pref == core.WatchOff
	s.opts.Poll = pref == core.WatchPolling
	s.watchMu.Unlock()

	if watchCancel != nil {
		watchCancel()
	}
	if pollCancel != nil {
		pollCancel()
	}
	if w != nil {
		w.Close()
	}

	switch pref {
	case core.WatchOff:
		s.setWatchMode(core.WatchModeStopped)
	case core.WatchPolling:
		s.startPolling(gen)
	default:
		s.startFSNotify(gen)
	}
	s.notify()
	return nil
}

// SetPollInterval updates the polling and git refresh interval. An active
// polling loop is restarted so the new value takes effect immediately.
func (s *Session) SetPollInterval(d time.Duration) {
	if d <= 0 {
		return
	}
	s.mu.Lock()
	s.pollEvery = d
	s.mu.Unlock()
	s.watchMu.Lock()
	s.opts.PollInterval = d
	polling := s.polling
	s.watchMu.Unlock()
	if polling {
		_ = s.SetWatch(core.WatchPolling)
	}
	s.notify()
}

func (s *Session) pollInterval() time.Duration {
	s.mu.RLock()
	d := s.pollEvery
	s.mu.RUnlock()
	if d <= 0 {
		return time.Second
	}
	return d
}

func (s *Session) startFSNotify(gen int) {
	ctx, cancel := context.WithCancel(s.ctx)
	w, err := watch.Start(ctx, watch.Options{
		Root:     s.root,
		Debounce: s.opts.Debounce,
		Filter:   s.watchFilter,
	})
	if err != nil {
		cancel()
		s.recordWarning("fsnotify unavailable, falling back to polling: " + err.Error())
		s.startPolling(gen)
		return
	}

	s.watchMu.Lock()
	if gen != s.watchGen {
		s.watchMu.Unlock()
		cancel()
		w.Close()
		return
	}
	s.watcher = w
	s.watchCancel = cancel
	s.watchMu.Unlock()

	s.setWatchMode(core.WatchModeFSNotify)
	go s.watchLoop(ctx, gen, w)
}

func (s *Session) startPolling(gen int) {
	s.watchMu.Lock()
	if gen != s.watchGen {
		s.watchMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.pollCancel = cancel
	s.polling = true
	s.watchMu.Unlock()

	s.setWatchMode(core.WatchModePolling)
	go s.pollLoop(ctx)
}

func (s *Session) watchLoop(ctx context.Context, gen int, w *watch.Watcher) {
	for {
		select {
		case evs, ok := <-w.Events():
			if !ok {
				return
			}
			s.enqueue(evs)
		case err, ok := <-w.Errors():
			if !ok {
				return
			}
			s.recordWarning("watcher: " + err.Error())

			s.watchMu.Lock()
			current := gen == s.watchGen && s.watcher == w
			if current {
				s.watcher = nil
				if s.watchCancel != nil {
					s.watchCancel()
					s.watchCancel = nil
				}
			}
			s.watchMu.Unlock()
			if !current {
				return
			}
			w.Close()
			s.startPolling(gen)
			return
		case <-ctx.Done():
			return
		}
	}
}

func (s *Session) enqueue(evs []watch.Event) {
	select {
	case s.eventCh <- evs:
	default:
		s.requestResync()
	}
}

func (s *Session) requestResync() {
	s.mu.Lock()
	s.resync = true
	s.mu.Unlock()
	select {
	case s.eventCh <- nil:
	default:
	}
}

func (s *Session) takeResync() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.resync
	s.resync = false
	return v
}

func (s *Session) setWatchMode(mode core.WatchMode) {
	s.mu.Lock()
	s.watchMode = mode
	s.mu.Unlock()
	s.notify()
}

func (s *Session) setErr(err error) {
	s.mu.Lock()
	s.errText = err.Error()
	s.mu.Unlock()
	s.notify()
}

func (s *Session) recordWarning(msg string) {
	s.mu.Lock()
	s.warnings = append(s.warnings, msg)
	if len(s.warnings) > 20 {
		s.warnings = s.warnings[len(s.warnings)-20:]
	}
	s.mu.Unlock()
	s.notify()
}

func (s *Session) notify() {
	select {
	case s.updates <- struct{}{}:
	default:
	}
}

func (s *Session) Updates() <-chan struct{} { return s.updates }
func (s *Session) Done() <-chan struct{}    { return s.closed }

func (s *Session) Close() {
	s.closeOnce.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		s.watchMu.Lock()
		w := s.watcher
		s.watcher = nil
		watchCancel := s.watchCancel
		s.watchCancel = nil
		pollCancel := s.pollCancel
		s.pollCancel = nil
		s.watchMu.Unlock()
		if watchCancel != nil {
			watchCancel()
		}
		if pollCancel != nil {
			pollCancel()
		}
		if w != nil {
			w.Close()
		}
		s.setWatchMode(core.WatchModeStopped)
		remove := !s.opts.KeepCache
		_ = s.store.Close(remove)
		close(s.closed)
	})
}

func (s *Session) watchFilter(rel string, isDir bool) bool {
	if s.rootFilter == nil {
		return watch.DefaultDirFilter(rel, isDir)
	}
	return s.rootFilter.Match(rel, isDir)
}

// View is a consistent copy of the UI state.
type View struct {
	Root          string
	Changes       []core.Change
	Stats         core.Stats
	StartedAt     time.Time
	BaselineLabel string
	Branch        string
	Head          *gitmode.Head
	WatchMode     core.WatchMode
	Scanning      bool
	Progress      core.ScanProgress
	Events        []core.Event
	Warnings      []string
	Err           string
	GitMode       bool
	Ready         bool
	CacheBytes    int64
}

func (s *Session) View() View {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v := View{
		Root:       s.root,
		StartedAt:  s.startedAt,
		WatchMode:  s.watchMode,
		Scanning:   s.scanning,
		Progress:   s.progress,
		Warnings:   append([]string(nil), s.warnings...),
		Err:        s.errText,
		GitMode:    s.opts.GitMode,
		Ready:      s.ready,
		CacheBytes: s.store.TotalBytes(),
		Head:       s.head,
		Branch:     s.branch,
	}
	for _, c := range s.changes {
		v.Changes = append(v.Changes, *c)
		v.Stats = v.Stats.Add(c)
	}
	sort.Slice(v.Changes, func(i, j int) bool { return v.Changes[i].Path < v.Changes[j].Path })
	v.Events = append([]core.Event(nil), s.events...)
	if s.opts.GitMode {
		if s.head != nil {
			v.BaselineLabel = "HEAD " + s.head.Short
		} else {
			v.BaselineLabel = "HEAD (unborn)"
		}
	} else if !s.startedAt.IsZero() {
		v.BaselineLabel = "started " + s.startedAt.Format("15:04:05")
	} else {
		v.BaselineLabel = "starting"
	}
	return v
}

func (s *Session) Changes() []core.Change {
	v := s.View()
	return v.Changes
}

func (s *Session) ChangeFor(rel string) *core.Change {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if c, ok := s.changes[rel]; ok {
		cp := *c
		return &cp
	}
	return nil
}

func (s *Session) BaselineState(rel string) *core.FileState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.baseline[rel]
}

func (s *Session) CurrentState(rel string) *core.FileState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current[rel]
}

func (s *Session) BaselineContent(rel string) ([]byte, error) {
	if s.opts.GitMode {
		if s.git == nil {
			return nil, errors.New("git mode unavailable")
		}
		return s.git.Show(context.Background(), rel)
	}
	s.mu.RLock()
	st := s.baseline[rel]
	s.mu.RUnlock()
	if st == nil {
		return nil, os.ErrNotExist
	}
	if !st.ContentCached {
		return nil, store.ErrNotCached
	}
	return s.store.Get(st.Hash)
}

func (s *Session) CurrentContent(rel string) ([]byte, error) {
	abs := filepath.Join(s.root, filepath.FromSlash(rel))
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, errors.New("is a directory")
	}
	if s.opts.MaxDiffBytes > 0 && info.Size() > s.opts.MaxDiffBytes {
		return nil, ErrTooLarge
	}
	return os.ReadFile(abs)
}

var ErrTooLarge = errors.New("file is too large for preview")

func (s *Session) AllPaths() []string {
	if s.opts.GitMode {
		return s.gitPaths(context.Background())
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	set := make(map[string]struct{}, len(s.baseline)+len(s.current))
	for p := range s.baseline {
		set[p] = struct{}{}
	}
	for p := range s.current {
		set[p] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func (s *Session) Reset(ctx context.Context) error {
	if s.opts.GitMode {
		return errors.New("baseline is HEAD in --git mode")
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.refreshBranch(ctx)
	return s.scanBaseline(ctx, true)
}

// refreshBranch updates the cached branch name for since-start sessions. It is
// best effort and silently keeps the previous value if git is unavailable.
func (s *Session) refreshBranch(ctx context.Context) {
	if s.gitInfo == nil {
		return
	}
	branch := s.gitInfo.Branch(ctx)
	s.mu.Lock()
	changed := s.branch != branch
	if changed {
		s.branch = branch
	}
	s.mu.Unlock()
	if changed {
		s.notify()
	}
}

func (s *Session) branchLoop() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.refreshBranch(s.ctx)
		}
	}
}

func (s *Session) cacheDir() string { return s.cacheID }

func cloneStates(in map[string]*core.FileState) map[string]*core.FileState {
	out := make(map[string]*core.FileState, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func under(prefix, rel string) bool {
	if prefix == "" || prefix == "." {
		return true
	}
	return rel == prefix || len(rel) > len(prefix) && rel[:len(prefix)+1] == prefix+"/"
}
