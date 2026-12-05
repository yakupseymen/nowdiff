package engine

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"sort"
	"time"

	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/diff"
	"github.com/yakupseymen/nowdiff/internal/snapshot"
	"github.com/yakupseymen/nowdiff/internal/watch"
)

const resyncReason = "resync"

func (s *Session) applyEvents(ctx context.Context, evs []watch.Event) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	touched := make(map[string]struct{})
	for _, ev := range evs {
		rel := path.Clean(ev.Path)
		if rel == "." || rel == "" {
			continue
		}
		if s.scanner.MatchPath(rel, ev.IsDir) {
			continue
		}
		if ev.IsDir {
			s.handleDirEvent(ctx, rel, ev.Op, touched)
			continue
		}
		s.updateFile(ctx, rel, touched)
	}
	s.rebuildChanges(touched, time.Now())
	s.notify()
}

func (s *Session) handleDirEvent(ctx context.Context, rel string, op watch.Op, touched map[string]struct{}) {
	if op == watch.OpRemove || op == watch.OpRename {
		s.deleteSubtree(rel, touched)
		return
	}
	s.scanSubtree(ctx, rel, touched)
}

func (s *Session) scanSubtree(ctx context.Context, rel string, touched map[string]struct{}) {
	states, warnings, err := s.scanner.ScanDir(ctx, rel, s.current)
	if len(warnings) > 0 {
		for _, w := range warnings {
			s.recordWarning(w)
		}
	}
	if err != nil {
		s.recordWarning("scan " + rel + ": " + err.Error())
		return
	}
	s.mu.Lock()
	for p := range s.current {
		if under(rel, p) {
			if _, ok := states[p]; !ok {
				delete(s.current, p)
				touched[p] = struct{}{}
			}
		}
	}
	for p, st := range states {
		s.current[p] = st
		touched[p] = struct{}{}
	}
	s.mu.Unlock()
}

func (s *Session) updateFile(ctx context.Context, rel string, touched map[string]struct{}) {
	abs := filepath.Join(s.root, filepath.FromSlash(rel))
	info, err := os.Lstat(abs)
	if err != nil {
		if s.hasChildren(rel) {
			s.deleteSubtree(rel, touched)
			return
		}
		s.mu.Lock()
		if _, ok := s.current[rel]; ok {
			delete(s.current, rel)
			touched[rel] = struct{}{}
		}
		s.mu.Unlock()
		return
	}
	if info.IsDir() {
		s.scanSubtree(ctx, rel, touched)
		return
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		s.mu.Lock()
		delete(s.current, rel)
		s.mu.Unlock()
		touched[rel] = struct{}{}
		return
	}
	s.mu.Lock()
	prev := s.current[rel]
	s.mu.Unlock()
	st, err := s.scanner.ReadState(abs, rel, prev)
	if err != nil {
		s.recordWarning(rel + ": " + err.Error())
		return
	}
	if st == nil {
		return
	}
	s.mu.Lock()
	s.current[rel] = st
	s.mu.Unlock()
	touched[rel] = struct{}{}
}

func (s *Session) hasChildren(rel string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	prefix := rel + "/"
	for p := range s.current {
		if len(p) > len(prefix) && p[:len(prefix)] == prefix {
			return true
		}
	}
	for p := range s.baseline {
		if len(p) > len(prefix) && p[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

func (s *Session) deleteSubtree(rel string, touched map[string]struct{}) {
	prefix := rel + "/"
	s.mu.Lock()
	defer s.mu.Unlock()
	for p := range s.current {
		if p == rel || len(p) > len(prefix) && p[:len(prefix)] == prefix {
			delete(s.current, p)
			touched[p] = struct{}{}
		}
	}
	for p := range s.baseline {
		if p == rel || len(p) > len(prefix) && p[:len(prefix)] == prefix {
			touched[p] = struct{}{}
		}
	}
}

func (s *Session) rebuildChanges(touched map[string]struct{}, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	paths := make(map[string]struct{}, len(touched)+len(s.changes))
	for p := range touched {
		paths[p] = struct{}{}
	}
	for _, c := range s.changes {
		paths[c.Path] = struct{}{}
		if c.OldPath != "" {
			paths[c.OldPath] = struct{}{}
		}
	}
	oldChanges := make(map[string]*core.Change, len(s.changes))
	for k, v := range s.changes {
		cp := *v
		oldChanges[k] = &cp
	}

	basic := make(map[string]*core.Change)
	for p := range paths {
		old := oldChanges[p]
		_, isTouched := touched[p]
		if c := s.basicChangeLocked(p, now, isTouched, old); c != nil {
			basic[p] = c
		}
	}

	pairedOld := make(map[string]struct{})
	s.pairRenamesLocked(basic, pairedOld)

	next := make(map[string]*core.Change, len(s.changes)+len(basic))
	for k, v := range s.changes {
		next[k] = v
	}
	for p := range paths {
		delete(next, p)
	}
	for p, c := range basic {
		next[p] = c
	}
	s.changes = next

	for p := range paths {
		old := oldChanges[p]
		cur := next[p]
		if cur != nil {
			if old == nil || old.Status != cur.Status || old.CurrentHash != cur.CurrentHash ||
				old.Added != cur.Added || old.Deleted != cur.Deleted || old.OldPath != cur.OldPath {
				s.addEventLocked(core.Event{
					Time:    now,
					Status:  cur.Status,
					Path:    cur.Path,
					OldPath: cur.OldPath,
					Added:   cur.Added,
					Deleted: cur.Deleted,
					Size:    cur.Size,
				})
			}
			continue
		}
		if old == nil {
			continue
		}
		if _, ok := pairedOld[p]; ok {
			continue
		}
		s.addEventLocked(core.Event{Time: now, Status: old.Status, Path: p, Note: "reverted"})
	}
}

func (s *Session) pairRenamesLocked(basic map[string]*core.Change, pairedOld map[string]struct{}) {
	var dels, adds []*core.Change
	for _, c := range basic {
		switch c.Status {
		case core.StatusDeleted:
			dels = append(dels, c)
		case core.StatusAdded:
			adds = append(adds, c)
		}
	}
	if len(dels) == 0 || len(adds) == 0 {
		return
	}
	sort.Slice(dels, func(i, j int) bool { return dels[i].Path < dels[j].Path })
	sort.Slice(adds, func(i, j int) bool { return adds[i].Path < adds[j].Path })
	used := make(map[string]struct{})
	hashCount := make(map[string]int)
	for _, d := range dels {
		if d.BaselineHash != "" {
			hashCount[d.BaselineHash]++
		}
	}
	for _, a := range adds {
		var match *core.Change
		addState := s.current[a.Path]
		if addState == nil {
			continue
		}
		if addState.Inode != 0 {
			for _, d := range dels {
				if _, ok := used[d.Path]; ok {
					continue
				}
				delState := s.baseline[d.Path]
				if delState != nil && delState.Inode == addState.Inode && delState.Dev == addState.Dev {
					match = d
					break
				}
			}
		}
		if match == nil && a.CurrentHash != "" && hashCount[a.CurrentHash] == 1 {
			for _, d := range dels {
				if _, ok := used[d.Path]; ok {
					continue
				}
				if d.BaselineHash == a.CurrentHash {
					match = d
					break
				}
			}
		}
		if match == nil {
			continue
		}
		used[match.Path] = struct{}{}
		pairedOld[match.Path] = struct{}{}
		delete(basic, match.Path)
		r := *a
		r.Status = core.StatusRenamed
		r.OldPath = match.Path
		r.BaselineHash = match.BaselineHash
		r.OldSize = match.OldSize
		r.BaselineOK = true
		r.Binary = a.Binary || match.Binary
		r.Added, r.Deleted, r.StatsKnown = s.renameStatsLocked(match.Path, a.Path)
		basic[a.Path] = &r
	}
}

func (s *Session) basicChangeLocked(rel string, now time.Time, touched bool, old *core.Change) *core.Change {
	b := s.baseline[rel]
	c := s.current[rel]
	if b == nil && c == nil {
		return nil
	}
	if b != nil && c != nil {
		if b.HashKnown && c.HashKnown && b.Hash == c.Hash {
			return nil
		}
		if !b.HashKnown && !c.HashKnown && b.Size == c.Size && b.ModTime.Equal(c.ModTime) {
			return nil
		}
	}
	ch := &core.Change{
		Path:        rel,
		Size:        stateSize(c),
		OldSize:     stateSize(b),
		BaselineOK:  b != nil,
		CurrentOK:   c != nil,
		Binary:      stateBinary(b) || stateBinary(c),
		LastChanged: now,
	}
	if old != nil {
		ch.LastChanged = old.LastChanged
	}
	if touched || old == nil {
		ch.LastChanged = now
	}
	switch {
	case b == nil:
		ch.Status = core.StatusAdded
		ch.CurrentHash = c.Hash
		ch.Added, ch.Deleted, ch.StatsKnown = s.addedStatsLocked(c)
	case c == nil:
		ch.Status = core.StatusDeleted
		ch.BaselineHash = b.Hash
		ch.Added, ch.Deleted, ch.StatsKnown = s.deletedStatsLocked(b)
	default:
		ch.Status = core.StatusModified
		ch.BaselineHash = b.Hash
		ch.CurrentHash = c.Hash
		ch.Added, ch.Deleted, ch.StatsKnown = s.modifiedStatsLocked(b, c)
	}
	return ch
}

func (s *Session) addedStatsLocked(c *core.FileState) (int, int, bool) {
	if c == nil || c.Binary {
		return 0, 0, false
	}
	if s.opts.MaxDiffBytes > 0 && c.Size > s.opts.MaxDiffBytes {
		return 0, 0, false
	}
	data, err := s.CurrentContent(c.Path)
	if err != nil {
		return 0, 0, false
	}
	return diff.LineCount(snapshot.DecodeText(data)), 0, true
}

func (s *Session) deletedStatsLocked(b *core.FileState) (int, int, bool) {
	if b == nil || b.Binary {
		return 0, 0, false
	}
	if s.opts.MaxDiffBytes > 0 && b.Size > s.opts.MaxDiffBytes {
		return 0, 0, false
	}
	data, err := s.baselineBytesLocked(b)
	if err != nil {
		return 0, 0, false
	}
	return 0, diff.LineCount(snapshot.DecodeText(data)), true
}

func (s *Session) modifiedStatsLocked(b, c *core.FileState) (int, int, bool) {
	if b == nil || c == nil || b.Binary || c.Binary {
		return 0, 0, false
	}
	if s.opts.MaxDiffBytes > 0 && b.Size+c.Size > s.opts.MaxDiffBytes {
		return 0, 0, false
	}
	a, err := s.baselineBytesLocked(b)
	if err != nil {
		return 0, 0, false
	}
	cur, err := s.CurrentContent(c.Path)
	if err != nil {
		return 0, 0, false
	}
	return diff.Stats(snapshot.DecodeText(a), snapshot.DecodeText(cur), s.opts.MaxDiffLines, s.opts.MaxDiffBytes)
}

func (s *Session) renameStatsLocked(oldPath, newPath string) (int, int, bool) {
	b := s.baseline[oldPath]
	c := s.current[newPath]
	if b == nil || c == nil || b.Binary || c.Binary {
		return 0, 0, false
	}
	if b.HashKnown && c.HashKnown && b.Hash == c.Hash {
		return 0, 0, true
	}
	return s.modifiedStatsLocked(b, c)
}

func (s *Session) baselineBytesLocked(st *core.FileState) ([]byte, error) {
	if st == nil || !st.ContentCached {
		return nil, os.ErrNotExist
	}
	return s.store.Get(st.Hash)
}

func (s *Session) addEventLocked(ev core.Event) {
	s.events = append(s.events, ev)
	if len(s.events) > 1000 {
		s.events = s.events[len(s.events)-1000:]
	}
}

func stateSize(st *core.FileState) int64 {
	if st == nil {
		return 0
	}
	return st.Size
}

func stateBinary(st *core.FileState) bool {
	return st != nil && st.Binary
}

func (s *Session) fullScan(reason string) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	old := s.current
	newCurrent, warnings, err := s.scanner.Scan(s.ctx, old)
	if err != nil {
		s.recordWarning("rescan: " + err.Error())
		return
	}
	for _, w := range warnings {
		s.recordWarning(w)
	}
	touched := make(map[string]struct{})
	for p, st := range newCurrent {
		if prev, ok := old[p]; !ok || !stateEqual(prev, st) {
			touched[p] = struct{}{}
		}
	}
	for p := range old {
		if _, ok := newCurrent[p]; !ok {
			touched[p] = struct{}{}
		}
	}
	s.mu.Lock()
	s.current = newCurrent
	s.mu.Unlock()
	s.rebuildChanges(touched, time.Now())
	s.notify()
}

func stateEqual(a, b *core.FileState) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.HashKnown && b.HashKnown {
		return a.Hash == b.Hash
	}
	return a.Size == b.Size && a.ModTime.Equal(b.ModTime)
}

func (s *Session) startPolling() {
	s.mu.Lock()
	if s.polling {
		s.mu.Unlock()
		return
	}
	s.polling = true
	s.mu.Unlock()
	s.setWatchMode(core.WatchModePolling)
	go s.pollLoop()
}

func (s *Session) pollLoop() {
	// The first baseline scan already captures the initial state. Waiting for
	// it avoids concurrent scans and keeps the polling loop from overwriting
	// the baseline with a stale rescan.
	select {
	case <-s.readyCh:
	case <-s.ctx.Done():
		return
	}
	timer := time.NewTimer(s.pollEvery)
	defer timer.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-timer.C:
			start := time.Now()
			s.fullScan("poll")
			dur := time.Since(start)
			next := s.pollEvery
			if dur > next/2 {
				next = dur * 2
			}
			if next < 500*time.Millisecond {
				next = 500 * time.Millisecond
			}
			if next > 10*time.Second {
				next = 10 * time.Second
			}
			s.pollEvery = next
			timer.Reset(next)
		}
	}
}
