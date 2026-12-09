package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yakupseymen/nowdiff/internal/config"
	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/engine"
)

func TestThemeLookupAndFallback(t *testing.T) {
	if got := themeByName("midnight"); got.name != "midnight" || got.chroma != "dracula" {
		t.Fatalf("midnight = %+v", got)
	}
	if got := themeByName("does-not-exist"); got.name != "default" {
		t.Fatalf("fallback = %+v", got)
	}
	if got := themeIndex("nord"); got != 2 {
		t.Fatalf("nord index = %d", got)
	}
	if got := themeNames(); len(got) != 5 {
		t.Fatalf("themes = %v", got)
	}
	if bgANSI("#163a1e") != "\x1b[48;2;22;58;30m" {
		t.Fatalf("bgANSI = %q", bgANSI("#163a1e"))
	}
	if bgANSI("not-a-color") != "" {
		t.Fatalf("bad bgANSI = %q", bgANSI("not-a-color"))
	}
}

func TestWatchHelpers(t *testing.T) {
	cases := []core.WatchPreference{core.WatchFSNotify, core.WatchPolling, core.WatchOff}
	for i, pref := range cases {
		if got := indexWatch(pref); got != i {
			t.Fatalf("indexWatch(%s) = %d", pref, got)
		}
	}
	if watchName(core.WatchPolling) != "polling" || watchName(core.WatchOff) != "off" || watchName(core.WatchFSNotify) != "fsnotify" {
		t.Fatal("unexpected watch names")
	}
}

func TestPreviewModeConversions(t *testing.T) {
	if previewModeString(modeSide) != config.PreviewSide {
		t.Fatal("side conversion")
	}
	if previewModeFromString(config.PreviewFull) != modeFull {
		t.Fatal("full conversion")
	}
	if previewModeFromString("bogus") != modeDiff {
		t.Fatal("bogus fallback")
	}
}

func TestThemeCycleUpdatesStyles(t *testing.T) {
	m := &model{
		opts:     Options{Color: false},
		theme:    themeByName("default"),
		settings: config.Defaults(),
		st:       newStyles(false, themeByName("default")),
	}
	m.changeSetting(settingTheme, 1)
	if m.theme.name != "midnight" {
		t.Fatalf("theme = %s", m.theme.name)
	}
	if m.settings.Theme != "midnight" {
		t.Fatalf("settings theme = %s", m.settings.Theme)
	}
	m.changeSetting(settingTheme, -1)
	if m.theme.name != "default" {
		t.Fatalf("wrapped theme = %s", m.theme.name)
	}
}

func TestIntervalCycle(t *testing.T) {
	opts := core.DefaultOptions()
	opts.Root = t.TempDir()
	sess, err := engine.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	m := &model{
		sess:     sess,
		settings: config.Defaults(),
		base:     core.DefaultOptions(),
	}
	m.settings.PollInterval = "1s"
	m.base.PollInterval = time.Second
	m.cycleInterval(1)
	if m.settings.PollInterval != "2s" {
		t.Fatalf("interval = %s", m.settings.PollInterval)
	}
	if m.base.PollInterval != 2*time.Second {
		t.Fatalf("base interval = %s", m.base.PollInterval)
	}
}

func TestSettingsHelpCoversEveryRow(t *testing.T) {
	for i := settingTheme; i <= settingPreview; i++ {
		if settingHelp(i) == "" {
			t.Fatalf("missing help for row %d", i)
		}
	}
}

func TestSettingsRowsAndRender(t *testing.T) {
	opts := core.DefaultOptions()
	opts.Root = t.TempDir()
	sess, err := engine.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	m := &model{
		sess:     sess,
		settings: config.Defaults(),
		theme:    themeByName("default"),
		st:       newStyles(false, themeByName("default")),
		w:        100,
		h:        40,
	}
	rows := m.settingRows()
	if len(rows) != 8 {
		t.Fatalf("rows = %d: %+v", len(rows), rows)
	}
	out := m.viewSettings()
	for _, want := range []string{"settings", "Theme", "Compact view", "Baseline", "Watch mode", "Poll interval"} {
		if !strings.Contains(out, want) {
			t.Fatalf("settings view missing %q:\n%s", want, out)
		}
	}
}

func TestCompactToggleKey(t *testing.T) {
	m := &model{
		opts:     Options{Color: false},
		theme:    themeByName("default"),
		settings: config.Defaults(),
		st:       newStyles(false, themeByName("default")),
		view:     engine.View{},
	}
	updated, _ := m.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	got := updated.(*model)
	if !got.compact {
		t.Fatal("compact should toggle on")
	}
	if !got.settings.Compact {
		t.Fatal("settings should record compact")
	}
	got.handleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	if got.compact {
		t.Fatal("compact should toggle off")
	}
}
