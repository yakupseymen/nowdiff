package core

import (
	"fmt"
	"io/fs"
	"time"
)

// Status is the change status of a file relative to the baseline.
type Status byte

const (
	StatusModified Status = 'M'
	StatusAdded    Status = 'A'
	StatusDeleted  Status = 'D'
	StatusRenamed  Status = 'R'
)

func (s Status) String() string {
	switch s {
	case StatusModified:
		return "M"
	case StatusAdded:
		return "A"
	case StatusDeleted:
		return "D"
	case StatusRenamed:
		return "R"
	default:
		return "?"
	}
}

// FileState is the snapshot metadata for one file.
type FileState struct {
	Path          string
	Size          int64
	ModTime       time.Time
	Mode          fs.FileMode
	Hash          string
	HashKnown     bool
	Binary        bool
	ContentCached bool
	Inode         uint64
	Dev           uint64
	LinkTarget    string
}

// Change describes one file changed since the baseline.
type Change struct {
	Path         string
	OldPath      string
	Status       Status
	Added        int
	Deleted      int
	Binary       bool
	Size         int64
	OldSize      int64
	LastChanged  time.Time
	StatsKnown   bool
	BaselineHash string
	CurrentHash  string
	BaselineOK   bool
	CurrentOK    bool
	Note         string
}

// Event is one entry in the session event log.
type Event struct {
	Time    time.Time
	Status  Status
	Path    string
	OldPath string
	Added   int
	Deleted int
	Size    int64
	Note    string
}

// Stats summarizes the current change set.
type Stats struct {
	Modified     int
	Added        int
	Deleted      int
	Renamed      int
	Files        int
	LinesAdded   int
	LinesDeleted int
}

func (s Stats) Add(c *Change) Stats {
	s.Files++
	s.LinesAdded += c.Added
	s.LinesDeleted += c.Deleted
	switch c.Status {
	case StatusModified:
		s.Modified++
	case StatusAdded:
		s.Added++
	case StatusDeleted:
		s.Deleted++
	case StatusRenamed:
		s.Renamed++
	}
	return s
}

func (s Stats) String() string {
	return fmt.Sprintf("M%d A%d D%d R%d +%d -%d", s.Modified, s.Added, s.Deleted, s.Renamed, s.LinesAdded, s.LinesDeleted)
}

// ScanProgress is sent while a baseline scan is running.
type ScanProgress struct {
	Scanned int
	Total   int
	Bytes   int64
	Current string
	Done    bool
	Err     error
}

// WatchPreference is the user-visible change source preference.
type WatchPreference string

const (
	WatchFSNotify WatchPreference = "fsnotify"
	WatchPolling  WatchPreference = "poll"
	WatchOff      WatchPreference = "off"
)

// WatchMode describes how the session is watching for changes.
type WatchMode int

const (
	WatchModeStarting WatchMode = iota
	WatchModeFSNotify
	WatchModePolling
	WatchModeGit
	WatchModeStopped
)

func (w WatchMode) String() string {
	switch w {
	case WatchModeFSNotify:
		return "fsnotify"
	case WatchModePolling:
		return "polling"
	case WatchModeGit:
		return "git"
	case WatchModeStopped:
		return "stopped"
	default:
		return "starting"
	}
}

// Options controls a session.
type Options struct {
	Root             string
	GitMode          bool
	IgnorePatterns   []string
	NoDefaultIgnores bool
	NoContentCache   bool
	KeepCache        bool
	NoWatch          bool
	Poll             bool
	PollInterval     time.Duration
	Debounce         time.Duration
	MaxContentSize   int64
	MaxHashSize      int64
	CacheMaxSize     int64
	CacheDir         string
	MaxDiffLines     int
	MaxDiffBytes     int64
}

// DefaultOptions returns the built-in defaults.
func DefaultOptions() Options {
	return Options{
		PollInterval:   time.Second,
		Debounce:       180 * time.Millisecond,
		MaxContentSize: 2 << 20,  // 2 MiB
		MaxHashSize:    64 << 20, // 64 MiB
		CacheMaxSize:   2 << 30,  // 2 GiB
		MaxDiffLines:   20000,
		MaxDiffBytes:   8 << 20, // 8 MiB
	}
}
