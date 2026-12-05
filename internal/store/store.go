package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Store is a content-addressed cache for baseline file contents. It prefers
// the on-disk session directory and falls back to a bounded in-memory map when
// the cache directory is not writable.
type Store struct {
	dir        string
	enabled    bool
	maxTotal   int64
	totalBytes int64
	diskOK     bool

	mu     sync.Mutex
	memory map[string][]byte
}

var ErrNotCached = errors.New("content is not cached")

func Hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// New creates a new content store. If dir is empty or cannot be created, the
// store operates in memory only.
func New(dir string, maxTotal int64) *Store {
	s := &Store{
		dir:      dir,
		enabled:  true,
		maxTotal: maxTotal,
		memory:   make(map[string][]byte),
	}
	if dir == "" {
		return s
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return s
	}
	s.diskOK = true
	return s
}

// Disable turns the cache off entirely.
func (s *Store) Disable() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enabled = false
	s.memory = nil
}

func (s *Store) Enabled() bool { return s.enabled }

func (s *Store) Dir() string { return s.dir }

// Put stores data under hash. It returns false when the cache is full or
// disabled. A nil error with false means the file can still be used, it just
// is not cached.
func (s *Store) Put(hash string, data []byte) (bool, error) {
	if !s.enabled || hash == "" {
		return false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	size := int64(len(data))
	if s.totalBytes+size > s.maxTotal && s.maxTotal > 0 {
		return false, nil
	}
	if s.diskOK {
		p := s.blobPath(hash)
		if _, err := os.Stat(p); err == nil {
			return true, nil
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			s.diskOK = false
		} else {
			tmp, err := os.CreateTemp(filepath.Dir(p), ".blob-*")
			if err == nil {
				_, werr := tmp.Write(data)
				cerr := tmp.Close()
				if werr == nil && cerr == nil {
					_ = os.Chmod(tmp.Name(), 0o600)
					if err := os.Rename(tmp.Name(), p); err == nil {
						s.totalBytes += size
						return true, nil
					}
				}
				_ = os.Remove(tmp.Name())
			}
			// Fall through to memory if the disk write failed.
			s.diskOK = false
		}
	}
	if _, ok := s.memory[hash]; ok {
		return true, nil
	}
	s.memory[hash] = append([]byte(nil), data...)
	s.totalBytes += size
	return true, nil
}

func (s *Store) Get(hash string) ([]byte, error) {
	if !s.enabled || hash == "" {
		return nil, ErrNotCached
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.diskOK {
		data, err := os.ReadFile(s.blobPath(hash))
		if err == nil {
			return data, nil
		}
	}
	if data, ok := s.memory[hash]; ok {
		return data, nil
	}
	return nil, ErrNotCached
}

func (s *Store) Has(hash string) bool {
	if !s.enabled || hash == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.memory[hash]; ok {
		return true
	}
	if s.diskOK {
		_, err := os.Stat(s.blobPath(hash))
		return err == nil
	}
	return false
}

func (s *Store) blobPath(hash string) string {
	if len(hash) < 2 {
		return filepath.Join(s.dir, "blobs", hash)
	}
	return filepath.Join(s.dir, "blobs", hash[:2], hash)
}

func (s *Store) TotalBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.totalBytes
}

func (s *Store) Close(remove bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.memory = nil
	if remove && s.diskOK && s.dir != "" {
		return os.RemoveAll(s.dir)
	}
	return nil
}

// CleanOld removes session directories older than maxAge from base.
func CleanOld(base string, maxAge time.Duration) {
	entries, err := os.ReadDir(base)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(base, e.Name()))
	}
}

func SessionDir(base string) (string, error) {
	if base == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(cache, "nowdiff")
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(base, fmt.Sprintf("session-%d-", time.Now().Unix()))
}
