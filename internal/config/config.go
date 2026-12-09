// Package config loads and stores the user's nowdiff preferences.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yakupseymen/nowdiff/internal/core"
)

// Settings are the preferences that can be changed from the settings overlay.
// CLI flags still take precedence when they are set explicitly.
type Settings struct {
	Theme        string `json:"theme,omitempty"`
	Compact      bool   `json:"compact,omitempty"`
	Watch        string `json:"watch,omitempty"`
	PollInterval string `json:"poll_interval,omitempty"`
	GitMode      bool   `json:"git_mode,omitempty"`
	ShowAll      bool   `json:"show_all,omitempty"`
	Follow       bool   `json:"follow,omitempty"`
	PreviewMode  string `json:"preview_mode,omitempty"`
}

const (
	ThemeDefault    = "default"
	PreviewDiff     = "diff"
	PreviewSide     = "side"
	PreviewFull     = "full"
	defaultInterval = "1s"
)

// Defaults returns the built-in preferences.
func Defaults() Settings {
	return Settings{
		Theme:        ThemeDefault,
		Watch:        string(core.WatchFSNotify),
		PollInterval: defaultInterval,
		PreviewMode:  PreviewDiff,
	}
}

// Normalize replaces unknown values with defaults and canonicalizes aliases.
func (s Settings) Normalize() Settings {
	d := Defaults()
	s.Theme = strings.ToLower(strings.TrimSpace(s.Theme))
	if s.Theme == "" {
		s.Theme = d.Theme
	}
	switch strings.ToLower(strings.TrimSpace(s.Watch)) {
	case string(core.WatchFSNotify), "auto":
		s.Watch = string(core.WatchFSNotify)
	case string(core.WatchPolling), "polling":
		s.Watch = string(core.WatchPolling)
	case string(core.WatchOff), "none", "disabled":
		s.Watch = string(core.WatchOff)
	default:
		s.Watch = d.Watch
	}
	dur, err := time.ParseDuration(strings.TrimSpace(s.PollInterval))
	if err != nil || dur <= 0 {
		s.PollInterval = d.PollInterval
	} else {
		s.PollInterval = dur.String()
	}
	switch strings.ToLower(strings.TrimSpace(s.PreviewMode)) {
	case PreviewSide, "side-by-side":
		s.PreviewMode = PreviewSide
	case PreviewFull, "file":
		s.PreviewMode = PreviewFull
	default:
		s.PreviewMode = PreviewDiff
	}
	return s
}

// PollDuration returns the normalized polling/refresh interval.
func (s Settings) PollDuration() time.Duration {
	dur, err := time.ParseDuration(strings.TrimSpace(s.PollInterval))
	if err != nil || dur <= 0 {
		dur, _ = time.ParseDuration(defaultInterval)
	}
	return dur
}

// Path returns the default config file path. It prefers XDG_CONFIG_HOME and
// falls back to the platform user config directory.
func Path() (string, error) {
	if base := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); base != "" {
		return filepath.Join(base, "nowdiff", "config.json"), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "nowdiff", "config.json"), nil
}

// Load reads the default config file. A missing file is not an error.
func Load() (Settings, error) {
	path, err := Path()
	if err != nil {
		return Defaults(), err
	}
	return LoadFrom(path)
}

// LoadFrom reads a specific config file. A missing file returns the defaults.
func LoadFrom(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Defaults(), nil
		}
		return Defaults(), err
	}
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return Defaults(), fmt.Errorf("parse %s: %w", path, err)
	}
	return s.Normalize(), nil
}

// Save writes the default config file atomically.
func Save(s Settings) error {
	path, err := Path()
	if err != nil {
		return err
	}
	return SaveTo(path, s)
}

// SaveTo writes a config file atomically with owner-only permissions.
func SaveTo(path string, s Settings) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.Normalize(), "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
