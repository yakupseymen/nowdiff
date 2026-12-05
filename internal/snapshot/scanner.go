package snapshot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/ignore"
	"github.com/yakupseymen/nowdiff/internal/store"
)

type Options struct {
	Root             string
	IgnorePatterns   []string
	NoDefaultIgnores bool
	MaxContentSize   int64
	MaxHashSize      int64
	NoContentCache   bool
	Store            *store.Store
	Workers          int
	OnProgress       func(core.ScanProgress)
}

type Scanner struct {
	opts Options
}

func New(opts Options) *Scanner {
	if opts.Workers <= 0 {
		opts.Workers = runtime.NumCPU() * 2
		if opts.Workers > 16 {
			opts.Workers = 16
		}
	}
	return &Scanner{opts: opts}
}

type job struct {
	abs  string
	rel  string
	info os.FileInfo
}

type result struct {
	state *core.FileState
	err   error
}

type warnings struct {
	mu   sync.Mutex
	list []string
}

func (w *warnings) add(format string, args ...any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.list) < 20 {
		w.list = append(w.list, fmt.Sprintf(format, args...))
	}
}

// Scan walks Root and returns metadata for every regular file. Existing states
// from previous are reused when size, mtime, and identity are unchanged.
func (s *Scanner) Scan(ctx context.Context, previous map[string]*core.FileState) (map[string]*core.FileState, []string, error) {
	info, err := os.Stat(s.opts.Root)
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() {
		return nil, nil, fmt.Errorf("%s is not a directory", s.opts.Root)
	}

	m := ignore.New(s.opts.Root)
	if !s.opts.NoDefaultIgnores {
		m.AddDefaults()
	}
	m.AddCLI(s.opts.IgnorePatterns)
	popRoot := m.LoadDir(s.opts.Root, "")
	defer popRoot()

	return s.scanWithMatcher(ctx, s.opts.Root, "", m, previous)
}

// ScanDir scans a subtree while still loading the ignore rules of its
// ancestors. relDir is slash-separated and relative to the scanner root.
func (s *Scanner) ScanDir(ctx context.Context, relDir string, previous map[string]*core.FileState) (map[string]*core.FileState, []string, error) {
	relDir = path.Clean(filepath.ToSlash(relDir))
	if relDir == "." || relDir == "" {
		return s.Scan(ctx, previous)
	}
	m := ignore.New(s.opts.Root)
	if !s.opts.NoDefaultIgnores {
		m.AddDefaults()
	}
	m.AddCLI(s.opts.IgnorePatterns)
	var pops []func()
	defer func() {
		for i := len(pops) - 1; i >= 0; i-- {
			pops[i]()
		}
	}()
	pops = append(pops, m.LoadDir(s.opts.Root, ""))
	absDir := s.opts.Root
	rel := ""
	for _, comp := range strings.Split(relDir, "/") {
		if comp == "" {
			continue
		}
		absDir = filepath.Join(absDir, comp)
		rel = path.Join(rel, comp)
		pops = append(pops, m.LoadDir(absDir, rel))
	}
	return s.scanWithMatcher(ctx, absDir, relDir, m, previous)
}

// MatchPath reports whether rel is ignored, loading nested ignore files along
// the path.
func (s *Scanner) MatchPath(rel string, isDir bool) bool {
	rel = path.Clean(filepath.ToSlash(rel))
	if rel == "." || rel == "" {
		return false
	}
	m := ignore.New(s.opts.Root)
	if !s.opts.NoDefaultIgnores {
		m.AddDefaults()
	}
	m.AddCLI(s.opts.IgnorePatterns)
	var pops []func()
	defer func() {
		for i := len(pops) - 1; i >= 0; i-- {
			pops[i]()
		}
	}()
	pops = append(pops, m.LoadDir(s.opts.Root, ""))
	absDir := s.opts.Root
	cur := ""
	parts := strings.Split(rel, "/")
	for i, comp := range parts {
		if comp == "" {
			continue
		}
		absDir = filepath.Join(absDir, comp)
		cur = path.Join(cur, comp)
		if i < len(parts)-1 {
			pops = append(pops, m.LoadDir(absDir, cur))
		}
	}
	return m.Match(rel, isDir)
}

// ReadState scans a single file. It is used by the live watcher.
func (s *Scanner) ReadState(abs, rel string, prev *core.FileState) (*core.FileState, error) {
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	return s.readState(abs, rel, info, prev)
}

func (s *Scanner) scanWithMatcher(ctx context.Context, absRoot, relRoot string, m *ignore.Matcher, previous map[string]*core.FileState) (map[string]*core.FileState, []string, error) {
	jobs := make(chan job, 256)
	results := make(chan result, 256)
	var wg sync.WaitGroup
	var warn warnings

	walkCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	walkErr := make(chan error, 1)
	go func() {
		err := s.walk(walkCtx, absRoot, relRoot, m, jobs, &warn)
		close(jobs)
		walkErr <- err
	}()

	for i := 0; i < s.opts.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				if walkCtx.Err() != nil {
					return
				}
				st, err := s.readState(j.abs, j.rel, j.info, previous[j.rel])
				select {
				case results <- result{state: st, err: err}:
				case <-walkCtx.Done():
					return
				}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(results)
	}()

	files := make(map[string]*core.FileState)
	var scanned int
	var bytes int64
	lastReport := time.Now()
	for res := range results {
		if res.err != nil {
			warn.add("%v", res.err)
			continue
		}
		if res.state == nil {
			continue
		}
		files[res.state.Path] = res.state
		scanned++
		bytes += res.state.Size
		if s.opts.OnProgress != nil && (time.Since(lastReport) > 100*time.Millisecond || scanned%500 == 0) {
			lastReport = time.Now()
			s.opts.OnProgress(core.ScanProgress{
				Scanned: scanned,
				Bytes:   bytes,
				Current: res.state.Path,
			})
		}
	}
	if err := <-walkErr; err != nil && !errors.Is(err, context.Canceled) {
		return nil, warn.list, err
	}
	if err := ctx.Err(); err != nil {
		return nil, warn.list, err
	}
	if s.opts.OnProgress != nil {
		s.opts.OnProgress(core.ScanProgress{
			Scanned: scanned,
			Bytes:   bytes,
			Done:    true,
		})
	}
	return files, warn.list, nil
}

func (s *Scanner) walk(ctx context.Context, absDir, relDir string, m *ignore.Matcher, jobs chan<- job, warn *warnings) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		warn.add("%s: %v", absDir, err)
		return nil
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := e.Name()
		rel := path.Join(relDir, name)
		info, err := e.Info()
		if err != nil {
			warn.add("%s: %v", rel, err)
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		isDir := info.IsDir()
		if m.Match(rel, isDir) {
			continue
		}
		if isDir {
			pop := m.LoadDir(filepath.Join(absDir, name), rel)
			err := s.walk(ctx, filepath.Join(absDir, name), rel, m, jobs, warn)
			pop()
			if err != nil {
				return err
			}
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		select {
		case jobs <- job{abs: filepath.Join(absDir, name), rel: rel, info: info}:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (s *Scanner) readState(abs, rel string, initial os.FileInfo, prev *core.FileState) (*core.FileState, error) {
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil
	}
	inode, dev := fileID(info)
	if prev != nil && prev.Size == info.Size() && prev.ModTime.Equal(info.ModTime()) &&
		prev.Inode == inode && prev.Dev == dev {
		return prev, nil
	}

	state := &core.FileState{
		Path:    rel,
		Size:    info.Size(),
		ModTime: info.ModTime(),
		Mode:    info.Mode(),
		Inode:   inode,
		Dev:     dev,
	}

	if info.Size() > s.opts.MaxHashSize && s.opts.MaxHashSize > 0 {
		head, _ := readHead(abs, 8192)
		state.Binary = LooksBinary(head)
		state.HashKnown = false
		return state, nil
	}

	const attempts = 3
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		f, err := os.Open(abs)
		if err != nil {
			return nil, err
		}
		before, err := f.Stat()
		if err != nil {
			f.Close()
			return nil, err
		}

		var data []byte
		var hash string
		var binary bool
		if before.Size() <= s.opts.MaxContentSize {
			data, err = io.ReadAll(f)
			if err != nil {
				f.Close()
				lastErr = err
				continue
			}
			sum := sha256.Sum256(data)
			hash = hex.EncodeToString(sum[:])
			binary = LooksBinary(headBytes(data, 8192))
		} else {
			head := make([]byte, 8192)
			n, rerr := io.ReadFull(f, head)
			if rerr != nil && !errors.Is(rerr, io.ErrUnexpectedEOF) && !errors.Is(rerr, io.EOF) {
				f.Close()
				lastErr = rerr
				continue
			}
			head = head[:n]
			binary = LooksBinary(head)
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				f.Close()
				lastErr = err
				continue
			}
			h := sha256.New()
			if _, err := io.Copy(h, f); err != nil {
				f.Close()
				lastErr = err
				continue
			}
			hash = hex.EncodeToString(h.Sum(nil))
		}

		after, err := f.Stat()
		f.Close()
		if err != nil {
			lastErr = err
			continue
		}
		if after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
			lastErr = fmt.Errorf("%s changed while scanning", rel)
			info = after
			continue
		}

		state.Size = after.Size()
		state.ModTime = after.ModTime()
		state.Hash = hash
		state.HashKnown = true
		state.Binary = binary

		if !s.opts.NoContentCache && s.opts.Store != nil && state.Size <= s.opts.MaxContentSize {
			if data == nil {
				data, err = os.ReadFile(abs)
				if err != nil {
					break
				}
			}
			cached, _ := s.opts.Store.Put(hash, data)
			state.ContentCached = cached
		}
		return state, nil
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return state, nil
}

func readHead(name string, n int) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	read, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:read], nil
}

func headBytes(data []byte, n int) []byte {
	if len(data) > n {
		return data[:n]
	}
	return data
}
