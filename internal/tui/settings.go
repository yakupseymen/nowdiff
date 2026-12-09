package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yakupseymen/nowdiff/internal/config"
	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/engine"
	"github.com/yakupseymen/nowdiff/internal/sanitize"
)

type settingKind int

const (
	settingTheme settingKind = iota
	settingCompact
	settingBaseline
	settingWatch
	settingInterval
	settingAll
	settingFollow
	settingPreview
)

type settingRow struct {
	kind  settingKind
	label string
}

var intervalChoices = []time.Duration{
	250 * time.Millisecond,
	500 * time.Millisecond,
	time.Second,
	2 * time.Second,
	5 * time.Second,
}

func (m *model) settingRows() []settingRow {
	rows := []settingRow{
		{settingTheme, "Theme"},
		{settingCompact, "Compact view"},
	}
	rows = append(rows, settingRow{settingBaseline, "Baseline"})
	if m.view.GitMode {
		rows = append(rows, settingRow{settingInterval, "Refresh interval"})
	} else {
		rows = append(rows, settingRow{settingWatch, "Watch mode"})
		if m.settings.Watch != string(core.WatchOff) {
			rows = append(rows, settingRow{settingInterval, "Poll interval"})
		}
	}
	rows = append(rows,
		settingRow{settingAll, "Show all files"},
		settingRow{settingFollow, "Follow newest"},
	)
	if !m.compact {
		rows = append(rows, settingRow{settingPreview, "Preview mode"})
	}
	return rows
}

func (m *model) settingValue(kind settingKind) string {
	switch kind {
	case settingTheme:
		return m.theme.name
	case settingCompact:
		return onOff(m.compact)
	case settingBaseline:
		value := "since start"
		if m.view.GitMode {
			value = "git HEAD"
		}
		if !m.sess.GitAvailable() {
			value += " (git unavailable)"
		}
		return value
	case settingWatch:
		return watchName(core.WatchPreference(m.settings.Watch))
	case settingInterval:
		return m.settings.PollDuration().String()
	case settingAll:
		return onOff(m.all)
	case settingFollow:
		return onOff(m.follow)
	case settingPreview:
		return modeName(m.mode)
	}
	return ""
}

func (m *model) handleSettingsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	rows := m.settingRows()
	if len(rows) == 0 {
		m.settingsOpen = false
		return m, nil
	}
	if m.settingsCursor >= len(rows) {
		m.settingsCursor = len(rows) - 1
	}
	if m.settingsCursor < 0 {
		m.settingsCursor = 0
	}
	switch msg.String() {
	case "esc", "s", "q":
		m.settingsOpen = false
		return m, nil
	case "j", "down":
		m.settingsCursor = (m.settingsCursor + 1) % len(rows)
		return m, nil
	case "k", "up":
		m.settingsCursor = (m.settingsCursor + len(rows) - 1) % len(rows)
		return m, nil
	case "g", "home":
		m.settingsCursor = 0
		return m, nil
	case "G", "end":
		m.settingsCursor = len(rows) - 1
		return m, nil
	case "h", "left":
		return m, m.changeSetting(rows[m.settingsCursor].kind, -1)
	case "l", "right", "enter", " ":
		return m, m.changeSetting(rows[m.settingsCursor].kind, 1)
	}
	return m, nil
}

func (m *model) changeSetting(kind settingKind, delta int) tea.Cmd {
	if delta == 0 {
		delta = 1
	}
	switch kind {
	case settingTheme:
		names := themeNames()
		next := (themeIndex(m.theme.name) + delta) % len(names)
		if next < 0 {
			next += len(names)
		}
		m.theme = themeByName(names[next])
		m.settings.Theme = m.theme.name
		m.st = newStyles(m.opts.Color, m.theme)
		m.persistSettings()
		m.setStatus("theme: " + m.theme.name)
		return m.ensurePreview()
	case settingCompact:
		m.compact = !m.compact
		m.settings.Compact = m.compact
		m.compactOffset = 0
		m.persistSettings()
		m.setStatus("compact view " + onOff(m.compact))
		return m.ensurePreview()
	case settingBaseline:
		if !m.sess.GitAvailable() {
			m.setStatus("baseline: git is unavailable here")
			return nil
		}
		return m.restartBaseline(!m.view.GitMode)
	case settingWatch:
		return m.cycleWatch(delta)
	case settingInterval:
		return m.cycleInterval(delta)
	case settingAll:
		m.all = !m.all
		m.refreshPaths(true)
		m.rebuildRows()
		m.syncSelection(false)
		m.persistSettings()
		m.setStatus("show all files " + onOff(m.all))
		return m.ensurePreview()
	case settingFollow:
		m.follow = !m.follow
		if m.follow {
			m.selectMostRecent()
		}
		m.persistSettings()
		m.setStatus("follow " + onOff(m.follow))
		return m.ensurePreview()
	case settingPreview:
		modes := []previewMode{modeDiff, modeSide, modeFull}
		next := 0
		for i, mode := range modes {
			if mode == m.mode {
				next = (i + delta) % len(modes)
				if next < 0 {
					next += len(modes)
				}
				break
			}
		}
		m.mode = modes[next]
		m.previewOffset = 0
		m.settings.PreviewMode = previewModeString(m.mode)
		m.persistSettings()
		m.setStatus("view: " + modeName(m.mode))
		return m.ensurePreview()
	}
	return nil
}

func (m *model) cycleWatch(delta int) tea.Cmd {
	prefs := []core.WatchPreference{core.WatchFSNotify, core.WatchPolling, core.WatchOff}
	current := indexWatch(core.WatchPreference(m.settings.Watch))
	next := (current + delta) % len(prefs)
	if next < 0 {
		next += len(prefs)
	}
	pref := prefs[next]
	if err := m.sess.SetWatch(pref); err != nil {
		m.setStatus("watch: " + err.Error())
		return nil
	}
	m.watchPref = pref
	m.settings.Watch = string(pref)
	m.base.NoWatch = pref == core.WatchOff
	m.base.Poll = pref == core.WatchPolling
	m.persistSettings()
	m.setStatus("watch: " + watchName(pref))
	return nil
}

func (m *model) cycleInterval(delta int) tea.Cmd {
	current := m.settings.PollDuration()
	idx := 0
	for i, d := range intervalChoices {
		if d == current {
			idx = i
			break
		}
	}
	next := (idx + delta) % len(intervalChoices)
	if next < 0 {
		next += len(intervalChoices)
	}
	d := intervalChoices[next]
	m.settings.PollInterval = d.String()
	m.base.PollInterval = d
	m.sess.SetPollInterval(d)
	m.persistSettings()
	m.setStatus("interval: " + d.String())
	return nil
}

func (m *model) restartBaseline(git bool) tea.Cmd {
	if m.newSession == nil {
		m.setStatus("baseline switch is unavailable")
		return nil
	}
	if git && !m.sess.GitAvailable() {
		m.setStatus("baseline: git is unavailable here")
		return nil
	}
	opts := m.base
	opts.Root = m.sess.Root()
	opts.GitMode = git
	opts.PollInterval = m.settings.PollDuration()
	if git {
		opts.NoWatch = false
		opts.Poll = false
	} else {
		opts.NoWatch = m.watchPref == core.WatchOff
		opts.Poll = m.watchPref == core.WatchPolling
	}
	m.restartGen++
	gen := m.restartGen
	m.switching = true
	m.settingsOpen = false
	m.setStatus("switching baseline…")
	return restartCmd(m.ctx, m.newSession, opts, gen, git)
}

func restartCmd(ctx context.Context, newSession func(core.Options) (*engine.Session, error), opts core.Options, gen int, git bool) tea.Cmd {
	return func() tea.Msg {
		sess, err := newSession(opts)
		if err != nil {
			return restartMsg{gen: gen, err: err, git: git}
		}
		if err := sess.Start(ctx); err != nil {
			sess.Close()
			return restartMsg{gen: gen, err: err, git: git}
		}
		return restartMsg{gen: gen, sess: sess, git: git}
	}
}

func (m *model) persistSettings() {
	m.settings.Theme = m.theme.name
	m.settings.Compact = m.compact
	m.settings.Watch = string(m.watchPref)
	m.settings.PollInterval = m.settings.PollDuration().String()
	m.settings.GitMode = m.base.GitMode
	m.settings.ShowAll = m.all
	m.settings.Follow = m.follow
	m.settings.PreviewMode = previewModeString(m.mode)
	if m.saveSettings == nil {
		return
	}
	if err := m.saveSettings(m.settings); err != nil {
		m.setStatus("settings: " + err.Error())
	}
}

func (m *model) viewSettings() string {
	rows := m.settingRows()
	var lines []string
	lines = append(lines, m.st.title.Render("settings"), "")
	labelWidth := 0
	for _, row := range rows {
		if len(row.label) > labelWidth {
			labelWidth = len(row.label)
		}
	}
	for i, row := range rows {
		value := m.settingValue(row.kind)
		line := "  " + padRight(row.label, labelWidth) + "   " + value
		if i == m.settingsCursor {
			line = m.st.selected.Width(labelWidth + 4 + len(value) + 4).Render(line)
		}
		lines = append(lines, line)
	}
	lines = append(lines, "")
	if len(rows) > 0 {
		lines = append(lines, m.st.dim.Render(settingHelp(rows[m.settingsCursor].kind)))
	}
	path := ""
	if p, err := config.Path(); err == nil {
		path = p
	}
	if path != "" {
		lines = append(lines, m.st.dim.Render("saved to "+sanitize.Text(path)))
	}
	lines = append(lines, m.st.dim.Render("←/→ or enter change · j/k move · esc close"))
	if m.switching {
		lines = append(lines, m.st.warn.Render("switching baseline…"))
	}
	box := m.st.overlay.Render(strings.Join(lines, "\n"))
	return box
}

func settingHelp(kind settingKind) string {
	switch kind {
	case settingTheme:
		return "Color palette for the UI and syntax highlighting."
	case settingCompact:
		return "Hide the file tree and stack only the changed hunks."
	case settingBaseline:
		return "Switch between a startup snapshot and git HEAD. This reseeds the baseline."
	case settingWatch:
		return "Switch between fsnotify, polling, and no live updates."
	case settingInterval:
		return "How often to poll the filesystem or refresh git status."
	case settingAll:
		return "Include unchanged files in the file tree."
	case settingFollow:
		return "Automatically select the most recently changed file."
	case settingPreview:
		return "Choose the default preview layout when compact view is off."
	}
	return ""
}

func watchName(pref core.WatchPreference) string {
	switch pref {
	case core.WatchPolling:
		return "polling"
	case core.WatchOff:
		return "off"
	default:
		return "fsnotify"
	}
}

func indexWatch(pref core.WatchPreference) int {
	switch pref {
	case core.WatchPolling:
		return 1
	case core.WatchOff:
		return 2
	default:
		return 0
	}
}

func padRight(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(s))
}
