package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yakupseymen/nowdiff/internal/core"
)

func TestDefaults(t *testing.T) {
	s := Defaults()
	if s.Theme != ThemeDefault {
		t.Fatalf("theme = %q", s.Theme)
	}
	if s.Watch != string(core.WatchFSNotify) {
		t.Fatalf("watch = %q", s.Watch)
	}
	if s.PollDuration() != time.Second {
		t.Fatalf("poll = %s", s.PollDuration())
	}
	if s.PreviewMode != PreviewDiff {
		t.Fatalf("preview = %q", s.PreviewMode)
	}
}

func TestNormalize(t *testing.T) {
	got := Settings{
		Theme:        " ",
		Watch:        "polling",
		PollInterval: "bogus",
		PreviewMode:  "side-by-side",
	}.Normalize()
	if got.Theme != ThemeDefault {
		t.Fatalf("theme = %q", got.Theme)
	}
	if got.Watch != string(core.WatchPolling) {
		t.Fatalf("watch = %q", got.Watch)
	}
	if got.PollInterval != "1s" {
		t.Fatalf("interval = %q", got.PollInterval)
	}
	if got.PreviewMode != PreviewSide {
		t.Fatalf("preview = %q", got.PreviewMode)
	}

	off := Settings{Watch: "none", PollInterval: "250ms"}.Normalize()
	if off.Watch != string(core.WatchOff) {
		t.Fatalf("watch = %q", off.Watch)
	}
	if off.PollInterval != "250ms" {
		t.Fatalf("interval = %q", off.PollInterval)
	}

	cased := Settings{Theme: "  Nord "}.Normalize()
	if cased.Theme != "nord" {
		t.Fatalf("theme = %q", cased.Theme)
	}
}

func TestLoadSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	want := Settings{
		Theme:        "nord",
		Compact:      true,
		Watch:        string(core.WatchPolling),
		PollInterval: "2s",
		GitMode:      true,
		ShowAll:      true,
		Follow:       true,
		PreviewMode:  PreviewFull,
	}
	if err := SaveTo(path, want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
	got, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestPathPrefersXDG(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "xdg"))
	got, err := Path()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "nowdiff", "config.json")
	if got != want {
		t.Fatalf("path = %q, want %q", got, want)
	}
}

func TestLoadMissingUsesDefaults(t *testing.T) {
	got, err := LoadFrom(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got != Defaults() {
		t.Fatalf("got %+v", got)
	}
}

func TestLoadInvalidFallsBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFrom(path)
	if err == nil {
		t.Fatal("expected a parse error")
	}
	if got != Defaults() {
		t.Fatalf("got %+v", got)
	}
}
