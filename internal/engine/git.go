package engine

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/diff"
	"github.com/yakupseymen/nowdiff/internal/gitmode"
	"github.com/yakupseymen/nowdiff/internal/snapshot"
	"github.com/yakupseymen/nowdiff/internal/store"
)

func (s *Session) startGit() error {
	if head, err := s.git.Head(s.ctx); err == nil {
		s.head = head
		s.branch = head.Branch
	} else if !s.git.HasHead(s.ctx) {
		s.head = nil
		s.branch = s.git.Branch(s.ctx)
	} else {
		s.setErr(err)
		return err
	}
	if err := s.refreshGit(s.ctx, true); err != nil {
		s.setErr(err)
		return err
	}
	s.mu.Lock()
	s.ready = true
	s.scanning = false
	s.watchMode = core.WatchModeGit
	s.mu.Unlock()
	s.notify()
	if !s.opts.NoWatch {
		go s.gitLoop()
	}
	return nil
}

func (s *Session) gitLoop() {
	interval := s.opts.PollInterval
	if interval <= 0 {
		interval = time.Second
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-timer.C:
			_ = s.refreshGit(s.ctx, false)
			timer.Reset(interval)
		}
	}
}

func (s *Session) refreshGit(ctx context.Context, initial bool) error {
	if s.git == nil {
		return nil
	}
	status, err := s.git.Status(ctx)
	if err != nil {
		return err
	}
	if head, err := s.git.Head(ctx); err == nil {
		s.mu.Lock()
		s.head = head
		s.branch = head.Branch
		s.mu.Unlock()
	}

	s.mu.RLock()
	old := make(map[string]*core.Change, len(s.changes))
	for k, v := range s.changes {
		cp := *v
		old[k] = &cp
	}
	s.mu.RUnlock()

	now := time.Now()
	next := make(map[string]*core.Change)
	for _, gc := range status {
		rel := gc.Path
		if rel == "" || rel == "." {
			continue
		}
		abs := filepath.Join(s.root, filepath.FromSlash(rel))
		isDir := false
		if info, err := os.Stat(abs); err == nil {
			isDir = info.IsDir()
		}
		if s.scanner.MatchPath(rel, isDir) {
			continue
		}
		if gc.Status == core.StatusRenamed && gc.OldPath == "" {
			gc.Status = core.StatusAdded
		}
		ch := s.gitChange(ctx, gc, now, old[rel])
		if ch == nil {
			continue
		}
		next[rel] = ch
	}
	pairGitRenames(next)

	s.mu.Lock()
	s.changes = next
	for path, cur := range next {
		prev := old[path]
		if prev == nil || prev.Status != cur.Status || prev.CurrentHash != cur.CurrentHash ||
			prev.Added != cur.Added || prev.Deleted != cur.Deleted || prev.OldPath != cur.OldPath {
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
	}
	if !initial {
		for path, prev := range old {
			if _, ok := next[path]; ok {
				continue
			}
			// A rename moved the old path into a new entry.
			renamed := false
			for _, cur := range next {
				if cur.OldPath == path {
					renamed = true
					break
				}
			}
			if !renamed {
				s.addEventLocked(core.Event{Time: now, Status: prev.Status, Path: path, Note: "reverted"})
			}
		}
	}
	s.mu.Unlock()
	s.notify()
	return nil
}

func (s *Session) gitChange(ctx context.Context, gc gitmode.Change, now time.Time, old *core.Change) *core.Change {
	rel := gc.Path
	abs := filepath.Join(s.root, filepath.FromSlash(rel))
	curInfo, curErr := os.Stat(abs)
	curExists := curErr == nil && !curInfo.IsDir()

	baselinePath := rel
	if gc.OldPath != "" {
		baselinePath = gc.OldPath
	}
	var baseBytes []byte
	baseOK := gc.Status != core.StatusAdded && !gc.Untracked
	if baseOK {
		data, err := s.git.Show(ctx, baselinePath)
		if err == nil {
			baseBytes = data
		} else {
			baseOK = false
		}
	}
	var curBytes []byte
	if curExists {
		if s.opts.MaxDiffBytes > 0 && curInfo.Size() > s.opts.MaxDiffBytes {
			curBytes = nil
		} else {
			if data, err := os.ReadFile(abs); err == nil {
				curBytes = data
			}
		}
	}
	if gc.Status == core.StatusAdded && !curExists {
		return nil
	}

	ch := &core.Change{
		Path:        rel,
		OldPath:     gc.OldPath,
		Status:      gc.Status,
		Size:        sizeOf(curInfo),
		OldSize:     int64(len(baseBytes)),
		BaselineOK:  baseOK,
		CurrentOK:   curExists,
		Binary:      snapshot.LooksBinary(headOf(baseBytes, 8192)) || snapshot.LooksBinary(headOf(curBytes, 8192)),
		LastChanged: now,
	}
	if baseOK {
		ch.BaselineHash = store.Hash(baseBytes)
	}
	if curExists {
		ch.CurrentHash = store.Hash(curBytes)
	}
	if gc.Status == core.StatusModified && ch.BaselineHash != "" && ch.BaselineHash == ch.CurrentHash {
		return nil
	}
	if old != nil {
		ch.LastChanged = old.LastChanged
		if old.CurrentHash == ch.CurrentHash && old.Status == ch.Status {
			ch.LastChanged = old.LastChanged
		} else {
			ch.LastChanged = now
		}
	}

	switch gc.Status {
	case core.StatusAdded:
		if !ch.Binary {
			ch.Added = diff.LineCount(snapshot.DecodeText(curBytes))
			ch.StatsKnown = true
		}
	case core.StatusDeleted:
		if !ch.Binary {
			ch.Deleted = diff.LineCount(snapshot.DecodeText(baseBytes))
			ch.StatsKnown = true
		}
	case core.StatusRenamed:
		if ch.BaselineHash != "" && ch.BaselineHash == ch.CurrentHash {
			ch.StatsKnown = true
		} else if !ch.Binary {
			ch.Added, ch.Deleted, ch.StatsKnown = diff.Stats(
				snapshot.DecodeText(baseBytes), snapshot.DecodeText(curBytes),
				s.opts.MaxDiffLines, s.opts.MaxDiffBytes)
		}
	default:
		if !ch.Binary {
			ch.Added, ch.Deleted, ch.StatsKnown = diff.Stats(
				snapshot.DecodeText(baseBytes), snapshot.DecodeText(curBytes),
				s.opts.MaxDiffLines, s.opts.MaxDiffBytes)
		}
	}
	return ch
}

// pairGitRenames folds a deleted tracked file and an untracked file with the
// same content into a single rename entry. Git only reports renames for staged
// changes, but the UI should also show a plain filesystem rename.
func pairGitRenames(changes map[string]*core.Change) {
	var dels, adds []*core.Change
	for _, c := range changes {
		switch {
		case c.Status == core.StatusDeleted && c.BaselineHash != "":
			dels = append(dels, c)
		case c.Status == core.StatusAdded && c.CurrentHash != "":
			adds = append(adds, c)
		}
	}
	if len(dels) == 0 || len(adds) == 0 {
		return
	}
	byHash := make(map[string]*core.Change, len(dels))
	delCount := make(map[string]int, len(dels))
	for _, d := range dels {
		byHash[d.BaselineHash] = d
		delCount[d.BaselineHash]++
	}
	addCount := make(map[string]int, len(adds))
	for _, a := range adds {
		addCount[a.CurrentHash]++
	}
	for _, a := range adds {
		if addCount[a.CurrentHash] != 1 || delCount[a.CurrentHash] != 1 {
			continue
		}
		d, ok := byHash[a.CurrentHash]
		if !ok {
			continue
		}
		r := *a
		r.Status = core.StatusRenamed
		r.OldPath = d.Path
		r.BaselineHash = d.BaselineHash
		r.BaselineOK = d.BaselineOK
		r.OldSize = d.OldSize
		r.Binary = a.Binary || d.Binary
		r.Added, r.Deleted, r.StatsKnown = 0, 0, true
		delete(changes, d.Path)
		changes[a.Path] = &r
	}
}

func (s *Session) gitPaths(ctx context.Context) []string {
	set := make(map[string]struct{})
	if s.git != nil {
		if files, err := s.git.ListFiles(ctx); err == nil {
			for _, f := range files {
				set[f] = struct{}{}
			}
		}
	}
	s.mu.RLock()
	for p := range s.changes {
		set[p] = struct{}{}
	}
	s.mu.RUnlock()
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func sizeOf(info os.FileInfo) int64 {
	if info == nil {
		return 0
	}
	return info.Size()
}

func headOf(data []byte, n int) []byte {
	if len(data) > n {
		return data[:n]
	}
	return data
}
