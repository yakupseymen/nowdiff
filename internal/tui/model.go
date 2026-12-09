package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/yakupseymen/nowdiff/internal/clipboard"
	"github.com/yakupseymen/nowdiff/internal/config"
	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/engine"
	"github.com/yakupseymen/nowdiff/internal/imageproto"
	"github.com/yakupseymen/nowdiff/internal/sanitize"
)

// Options controls the interactive UI.
type Options struct {
	All          bool
	Color        bool
	Base         core.Options
	Settings     config.Settings
	SaveSettings func(config.Settings) error
	NewSession   func(core.Options) (*engine.Session, error)
}

type focusPane int

const (
	focusTree focusPane = iota
	focusPreview
)

type model struct {
	ctx  context.Context
	sess *engine.Session
	opts Options
	st   styles

	theme     theme
	settings  config.Settings
	watchPref core.WatchPreference

	base         core.Options
	newSession   func(core.Options) (*engine.Session, error)
	saveSettings func(config.Settings) error

	w, h int
	view engine.View

	treeW     int
	resizing  bool
	resizeOff int

	all         bool
	allPaths    []string
	allPathsAt  time.Time
	collapsed   map[string]bool
	sortMode    int
	filter      string
	filtering   bool
	filterInput textinput.Model
	filterSaved string

	compact       bool
	compactState  compactState
	compactKey    string
	compactGen    int
	compactOffset int
	compactTotal  int

	rows       []row
	sel        int
	selPath    string
	treeScroll int
	follow     bool
	focus      focusPane

	mode          previewMode
	preview       previewState
	previewGen    int
	previewKey    string
	previewOffset int
	previewTotal  int

	helpOpen       bool
	logOpen        bool
	logOffset      int
	settingsOpen   bool
	settingsCursor int
	confirmReset   bool

	sessGen    int
	restartGen int
	switching  bool

	status   string
	statusAt time.Time

	footerHits []footerHit
}

type footerAction int

const (
	footerNone footerAction = iota
	footerSettings
	footerHelp
)

type footerHit struct {
	x0, x1 int
	action footerAction
}

type footerSegment struct {
	text   string
	action footerAction
}

type sessionMsg struct{ gen int }
type sessionDoneMsg struct{ gen int }
type restartMsg struct {
	gen  int
	sess *engine.Session
	err  error
	git  bool
}
type tickMsg time.Time
type resetMsg struct{ err error }
type copiedMsg struct{ err error }

func Run(ctx context.Context, sess *engine.Session, opts Options) error {
	ti := textinput.New()
	ti.Placeholder = "filter…"
	ti.CharLimit = 200
	settings := opts.Settings.Normalize()
	th := themeByName(settings.Theme)
	settings.Theme = th.name
	m := &model{
		ctx:          ctx,
		sess:         sess,
		opts:         opts,
		st:           newStyles(opts.Color, th),
		theme:        th,
		settings:     settings,
		watchPref:    core.WatchPreference(settings.Watch),
		base:         opts.Base,
		newSession:   opts.NewSession,
		saveSettings: opts.SaveSettings,
		all:          opts.All,
		compact:      settings.Compact,
		collapsed:    make(map[string]bool),
		filterInput:  ti,
		previewKey:   "init",
		mode:         previewModeFromString(settings.PreviewMode),
		follow:       settings.Follow,
		sessGen:      1,
	}
	p := tea.NewProgram(m,
		tea.WithAltScreen(),
		tea.WithMouseCellMotion(),
		tea.WithContext(ctx),
	)
	_, err := p.Run()
	m.sess.Close()
	return err
}

func (m *model) Init() tea.Cmd {
	m.view = m.sess.View()
	m.refreshPaths(true)
	m.rebuildRows()
	m.syncSelection(false)
	cmd := m.ensurePreview()
	return tea.Batch(cmd, waitForSession(m.sess, m.sessGen), tickCmd())
}

func waitForSession(sess *engine.Session, gen int) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-sess.Updates():
			return sessionMsg{gen: gen}
		case <-sess.Done():
			return sessionDoneMsg{gen: gen}
		}
	}
}

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.clampScroll()
		return m, m.ensurePreview()

	case sessionMsg:
		if msg.gen != m.sessGen {
			return m, nil
		}
		m.view = m.sess.View()
		m.refreshPaths(false)
		before := m.selectedPath()
		m.rebuildRows()
		m.syncSelection(m.follow)
		cmd := m.ensurePreview()
		if before != m.selectedPath() {
			m.previewOffset = 0
		}
		return m, tea.Batch(cmd, waitForSession(m.sess, m.sessGen))

	case sessionDoneMsg:
		if msg.gen == m.sessGen && !m.switching {
			m.setStatus("session stopped")
		}
		return m, nil

	case restartMsg:
		if msg.gen != m.restartGen {
			if msg.sess != nil {
				msg.sess.Close()
			}
			return m, nil
		}
		m.switching = false
		if msg.err != nil {
			m.setStatus("baseline switch failed: " + msg.err.Error())
			return m, nil
		}
		old := m.sess
		m.sess = msg.sess
		m.sessGen++
		m.base.GitMode = msg.git
		m.settings.GitMode = msg.git
		m.view = m.sess.View()
		m.allPaths = nil
		m.preview = previewState{}
		m.previewKey = ""
		m.previewGen++
		m.compactKey = ""
		m.compactGen++
		m.compactOffset = 0
		m.previewOffset = 0
		m.treeScroll = 0
		m.collapsed = make(map[string]bool)
		m.refreshPaths(true)
		m.rebuildRows()
		m.syncSelection(false)
		m.persistSettings()
		m.setStatus("baseline: " + m.baselineLabel(msg.git))
		cmd := m.ensurePreview()
		old.Close()
		return m, tea.Batch(cmd, waitForSession(m.sess, m.sessGen))

	case tickMsg:
		m.view = m.sess.View()
		if m.status != "" && time.Since(m.statusAt) > 3*time.Second {
			m.status = ""
		}
		m.rebuildRows()
		m.syncSelection(m.follow)
		return m, tickCmd()

	case previewMsg:
		if msg.gen != m.previewGen {
			return m, nil
		}
		m.preview = msg.state
		m.previewTotal = 0
		return m, nil

	case compactMsg:
		if msg.gen != m.compactGen {
			return m, nil
		}
		m.compactState = msg.state
		if m.compactOffset > len(m.compactState.lines) {
			m.compactOffset = 0
		}
		return m, nil

	case resetMsg:
		m.confirmReset = false
		if msg.err != nil {
			m.setStatus("reset failed: " + msg.err.Error())
		} else {
			m.setStatus("baseline reset")
			m.view = m.sess.View()
			m.rebuildRows()
			m.syncSelection(false)
			return m, m.ensurePreview()
		}
		return m, nil

	case copiedMsg:
		if msg.err != nil {
			m.setStatus("copy failed: " + msg.err.Error())
		} else {
			m.setStatus("path copied")
		}
		return m, nil

	case tea.MouseMsg:
		return m, m.handleMouse(msg)

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m *model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if m.confirmReset {
		switch key {
		case "y", "Y", "enter":
			return m, resetCmd(m.sess)
		case "n", "N", "esc", "q":
			m.confirmReset = false
		}
		return m, nil
	}
	if m.settingsOpen {
		return m.handleSettingsKey(msg)
	}
	if m.helpOpen {
		switch key {
		case "esc", "?", "q", "enter":
			m.helpOpen = false
		}
		return m, nil
	}
	if m.logOpen {
		switch key {
		case "esc", "l", "q":
			m.logOpen = false
		case "j", "down":
			m.logOffset++
		case "k", "up":
			if m.logOffset > 0 {
				m.logOffset--
			}
		case "g", "home":
			m.logOffset = 0
		case "G", "end":
			m.logOffset = len(m.view.Events)
		}
		return m, nil
	}
	if m.filtering {
		switch key {
		case "enter":
			m.filtering = false
			m.filter = m.filterInput.Value()
			m.filterInput.Blur()
			m.rebuildRows()
			m.syncSelection(false)
			return m, m.ensurePreview()
		case "esc":
			m.filtering = false
			m.filter = m.filterSaved
			m.filterInput.Blur()
			m.rebuildRows()
			m.syncSelection(false)
			return m, m.ensurePreview()
		}
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(msg)
		m.filter = m.filterInput.Value()
		m.rebuildRows()
		m.syncSelection(false)
		return m, tea.Batch(cmd, m.ensurePreview())
	}

	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit

	case "?", "F1":
		m.helpOpen = true
		return m, nil

	case "j", "down":
		if m.compact {
			m.scrollCompact(1)
			return m, nil
		}
		if m.focus == focusPreview {
			m.scrollPreview(1)
			return m, nil
		}
		m.moveSelection(1)
		return m, m.ensurePreview()
	case "k", "up":
		if m.compact {
			m.scrollCompact(-1)
			return m, nil
		}
		if m.focus == focusPreview {
			m.scrollPreview(-1)
			return m, nil
		}
		m.moveSelection(-1)
		return m, m.ensurePreview()
	case "g", "home":
		if m.compact {
			m.compactOffset = 0
			return m, nil
		}
		m.sel = 0
		m.syncSelectedPath()
		return m, m.ensurePreview()
	case "G", "end":
		if m.compact {
			m.compactOffset = maxInt(len(m.compactState.lines)-m.treeInnerHeight(), 0)
			return m, nil
		}
		if len(m.rows) > 0 {
			m.sel = len(m.rows) - 1
			m.syncSelectedPath()
		}
		return m, m.ensurePreview()
	case "ctrl+d", "pgdown":
		if m.compact {
			m.scrollCompact(m.compactPage())
			return m, nil
		}
		if m.focus == focusPreview {
			m.scrollPreview(m.previewPage())
			return m, nil
		}
		m.moveSelection(m.previewPage())
		return m, m.ensurePreview()
	case "ctrl+u", "pgup":
		if m.compact {
			m.scrollCompact(-m.compactPage())
			return m, nil
		}
		if m.focus == focusPreview {
			m.scrollPreview(-m.previewPage())
			return m, nil
		}
		m.moveSelection(-m.previewPage())
		return m, m.ensurePreview()

	case "enter", " ", "right":
		if m.compact {
			return m, nil
		}
		r := m.selectedRow()
		if r == nil {
			return m, nil
		}
		if r.dir {
			if key == "right" {
				delete(m.collapsed, r.path)
			} else {
				m.collapsed[r.path] = !m.collapsed[r.path]
			}
			m.rebuildRows()
			m.syncSelection(false)
			return m, m.ensurePreview()
		}
		if key == "right" || key == "enter" {
			m.focus = focusPreview
		}
		return m, m.ensurePreview()

	case "left", "h":
		if m.compact {
			return m, nil
		}
		if m.focus == focusPreview {
			m.focus = focusTree
			return m, nil
		}
		r := m.selectedRow()
		if r == nil {
			return m, nil
		}
		if r.dir && !m.collapsed[r.path] {
			m.collapsed[r.path] = true
			m.rebuildRows()
			m.syncSelection(false)
			return m, m.ensurePreview()
		}
		parent := parentPath(r.path)
		if parent == "" {
			return m, nil
		}
		for i := len(m.rows) - 1; i >= 0; i-- {
			if m.rows[i].path == parent {
				m.sel = i
				m.syncSelectedPath()
				break
			}
		}
		return m, m.ensurePreview()

	case "tab":
		if m.compact {
			return m, nil
		}
		if m.focus == focusTree {
			m.focus = focusPreview
		} else {
			m.focus = focusTree
		}
		return m, nil

	case "f":
		m.follow = !m.follow
		if m.follow {
			m.selectMostRecent()
		}
		m.persistSettings()
		m.setStatus(fmt.Sprintf("follow %s", onOff(m.follow)))
		return m, m.ensurePreview()
	case "a":
		m.all = !m.all
		m.refreshPaths(true)
		m.rebuildRows()
		m.syncSelection(false)
		m.persistSettings()
		m.setStatus(fmt.Sprintf("show all files %s", onOff(m.all)))
		return m, m.ensurePreview()
	case "c":
		m.compact = !m.compact
		m.settings.Compact = m.compact
		m.compactOffset = 0
		m.persistSettings()
		m.setStatus("compact view " + onOff(m.compact))
		return m, m.ensurePreview()
	case "s":
		m.settingsOpen = true
		m.settingsCursor = 0
		return m, nil
	case "t":
		m.sortMode = (m.sortMode + 1) % 3
		m.rebuildRows()
		m.syncSelection(false)
		m.setStatus("sort: " + sortName(m.sortMode))
		return m, m.ensurePreview()
	case "d":
		if m.mode == modeFull {
			m.mode = modeDiff
		} else if m.mode == modeDiff {
			m.mode = modeSide
		} else {
			m.mode = modeDiff
		}
		m.previewOffset = 0
		m.settings.PreviewMode = previewModeString(m.mode)
		m.persistSettings()
		m.setStatus("view: " + modeName(m.mode))
		return m, m.ensurePreview()
	case "p":
		if m.mode == modeFull {
			m.mode = modeDiff
		} else {
			m.mode = modeFull
		}
		m.previewOffset = 0
		m.settings.PreviewMode = previewModeString(m.mode)
		m.persistSettings()
		m.setStatus("view: " + modeName(m.mode))
		return m, m.ensurePreview()
	case "r":
		if m.sess.GitMode() {
			m.setStatus("baseline is git HEAD; reset unavailable")
			return m, nil
		}
		m.confirmReset = true
		return m, nil
	case "l":
		m.logOpen = true
		m.logOffset = 0
		return m, nil
	case "/":
		m.filtering = true
		m.filterSaved = m.filter
		m.filterInput.SetValue(m.filter)
		m.filterInput.CursorEnd()
		m.filterInput.Focus()
		return m, textinput.Blink
	case "y":
		p := m.selectedPath()
		if p == "" {
			return m, nil
		}
		return m, copyCmd(p)
	case "esc":
		if m.filter != "" {
			m.filter = ""
			m.filterInput.SetValue("")
			m.rebuildRows()
			m.syncSelection(false)
			return m, m.ensurePreview()
		}
		return m, nil
	}
	return m, nil
}

func (m *model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	if m.helpOpen || m.logOpen || m.confirmReset || m.settingsOpen {
		return nil
	}
	if msg.Type == tea.MouseLeft && msg.Y == m.h-1 {
		for _, hit := range m.footerHits {
			if msg.X >= hit.x0 && msg.X < hit.x1 {
				switch hit.action {
				case footerSettings:
					m.settingsOpen = true
					m.settingsCursor = 0
				case footerHelp:
					m.helpOpen = true
				}
				return nil
			}
		}
		return nil
	}
	if m.compact {
		switch msg.Type {
		case tea.MouseWheelUp:
			m.scrollCompact(-3)
		case tea.MouseWheelDown:
			m.scrollCompact(3)
		}
		return nil
	}

	// Drag the divider between the tree and the preview to resize the sidebar.
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft && m.onDivider(msg.X, msg.Y) {
		m.resizing = true
		m.resizeOff = msg.X - m.dividerX()
		return nil
	}
	if m.resizing {
		switch {
		case msg.Action == tea.MouseActionMotion || msg.Type == tea.MouseMotion:
			m.treeW = m.clampTreeWidth(msg.X - 1 - m.resizeOff)
		case msg.Action == tea.MouseActionRelease || msg.Type == tea.MouseRelease:
			m.resizing = false
			m.resizeOff = 0
			return m.ensurePreview()
		}
		return nil
	}

	switch msg.Type {
	case tea.MouseWheelUp:
		if m.previewPaneX() <= msg.X {
			m.scrollPreview(-3)
		} else {
			m.moveSelection(-3)
		}
		return m.ensurePreview()
	case tea.MouseWheelDown:
		if m.previewPaneX() <= msg.X {
			m.scrollPreview(3)
		} else {
			m.moveSelection(3)
		}
		return m.ensurePreview()
	case tea.MouseLeft:
		if msg.Y < 1 || m.h <= 0 {
			return nil
		}
		if msg.X < m.previewPaneX() {
			idx := m.treeScroll + (msg.Y - 2)
			if idx >= 0 && idx < len(m.rows) {
				m.sel = idx
				m.syncSelectedPath()
				m.focus = focusTree
				if m.rows[idx].dir {
					m.collapsed[m.rows[idx].path] = !m.collapsed[m.rows[idx].path]
					m.rebuildRows()
					m.syncSelection(false)
				}
				return m.ensurePreview()
			}
		} else {
			m.focus = focusPreview
		}
	}
	return nil
}

func resetCmd(sess *engine.Session) tea.Cmd {
	return func() tea.Msg {
		return resetMsg{err: sess.Reset(context.Background())}
	}
}

func copyCmd(path string) tea.Cmd {
	return func() tea.Msg {
		return copiedMsg{err: clipboard.Copy(path)}
	}
}

func (m *model) selectMostRecent() {
	best := -1
	var latest time.Time
	for i, r := range m.rows {
		if r.dir || r.change == nil {
			continue
		}
		if best == -1 || r.change.LastChanged.After(latest) {
			best = i
			latest = r.change.LastChanged
		}
	}
	if best >= 0 {
		m.sel = best
		m.syncSelectedPath()
	}
}

func (m *model) refreshPaths(force bool) {
	if !m.all {
		m.allPaths = nil
		return
	}
	if !force && time.Since(m.allPathsAt) < 2*time.Second {
		return
	}
	m.allPaths = m.sess.AllPaths()
	m.allPathsAt = time.Now()
}

func (m *model) rebuildRows() {
	tree := buildTree(m.view.Changes, m.allPaths, m.all)
	m.rows = flattenTree(tree, m.collapsed, m.filter, m.sortMode)
}

func (m *model) syncSelection(follow bool) {
	if len(m.rows) == 0 {
		m.sel = -1
		m.selPath = ""
		return
	}
	if follow {
		m.selectMostRecent()
	}
	if m.selPath != "" {
		for i, r := range m.rows {
			if r.path == m.selPath {
				m.sel = i
				m.ensureTreeVisible()
				return
			}
		}
	}
	if m.sel < 0 || m.sel >= len(m.rows) {
		m.sel = 0
	}
	m.syncSelectedPath()
	m.ensureTreeVisible()
}

func (m *model) syncSelectedPath() {
	if m.sel >= 0 && m.sel < len(m.rows) {
		m.selPath = m.rows[m.sel].path
		m.ensureTreeVisible()
	}
}

func (m *model) moveSelection(delta int) {
	if len(m.rows) == 0 {
		return
	}
	m.sel += delta
	if m.sel < 0 {
		m.sel = 0
	}
	if m.sel >= len(m.rows) {
		m.sel = len(m.rows) - 1
	}
	m.syncSelectedPath()
}

func (m *model) selectedRow() *row {
	if m.sel < 0 || m.sel >= len(m.rows) {
		return nil
	}
	r := m.rows[m.sel]
	return &r
}

func (m *model) selectedPath() string {
	if r := m.selectedRow(); r != nil {
		return r.path
	}
	return ""
}

func (m *model) selectedChange() *core.Change {
	if r := m.selectedRow(); r != nil {
		return r.change
	}
	return nil
}

func (m *model) ensurePreview() tea.Cmd {
	if m.compact {
		return m.ensureCompact()
	}
	path := m.selectedPath()
	c := m.selectedChange()
	width := m.previewContentWidth()
	height := m.treeInnerHeight()
	key := previewKey(path, c, m.mode, width, height, m.opts.Color, m.theme.name)
	if key == m.previewKey {
		return nil
	}
	m.previewKey = key
	m.previewGen++
	m.previewOffset = 0
	m.previewTotal = 0
	gen := m.previewGen
	return loadPreview(m.sess, path, c, m.mode, gen, width, height, m.opts.Color, m.theme.name)
}

func (m *model) ensureCompact() tea.Cmd {
	if !m.compact {
		return nil
	}
	changes := m.compactChanges()
	m.compactTotal = len(changes)
	key := compactKey(changes, m.theme.name, compactContext)
	if key == m.compactKey {
		return nil
	}
	m.compactKey = key
	m.compactGen++
	gen := m.compactGen
	return loadCompact(m.sess, changes, m.theme.name, compactContext, gen)
}

func (m *model) compactChanges() []core.Change {
	out := make([]core.Change, 0, len(m.view.Changes))
	for _, c := range m.view.Changes {
		if matchesFilter(c.Path, m.filter) {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := &out[i], &out[j]
		switch m.sortMode {
		case 1:
			ra, rb := statusRank(a), statusRank(b)
			if ra != rb {
				return ra < rb
			}
		case 2:
			if !a.LastChanged.Equal(b.LastChanged) {
				return a.LastChanged.After(b.LastChanged)
			}
		}
		return a.Path < b.Path
	})
	return out
}

func (m *model) scrollCompact(delta int) {
	height := m.treeInnerHeight()
	max := len(m.compactState.lines) - height
	if max < 0 {
		max = 0
	}
	m.compactOffset += delta
	if m.compactOffset < 0 {
		m.compactOffset = 0
	}
	if m.compactOffset > max {
		m.compactOffset = max
	}
}

func (m *model) previewPage() int {
	h := m.previewBodyHeight()
	if h < 2 {
		return 1
	}
	return h - 1
}

func (m *model) compactPage() int {
	h := m.treeInnerHeight()
	if h < 2 {
		return 1
	}
	return h - 1
}

func (m *model) previewContentWidth() int {
	w := m.w - m.previewPaneX() - 2
	if w < 8 {
		w = 8
	}
	return w
}

func (m *model) scrollPreview(delta int) {
	m.previewOffset += delta
	if m.previewOffset < 0 {
		m.previewOffset = 0
	}
	max := m.previewTotal
	if max > 0 {
		max -= m.previewBodyHeight()
		if max < 0 {
			max = 0
		}
		if m.previewOffset > max {
			m.previewOffset = max
		}
	}
}

func (m *model) previewBodyHeight() int {
	h := m.h - 5
	if h < 1 {
		h = 1
	}
	return h
}

func (m *model) treeInnerHeight() int {
	h := m.h - 4
	if h < 1 {
		h = 1
	}
	return h
}

func (m *model) treeInnerWidth() int {
	if m.treeW > 0 {
		return m.clampTreeWidth(m.treeW)
	}
	w := m.w * 38 / 100
	if w < 24 {
		w = 24
	}
	if w > 64 {
		w = 64
	}
	if m.w > 0 && w > m.w-20 {
		w = m.w - 20
	}
	if w < 10 {
		w = 10
	}
	return w
}

func (m *model) clampTreeWidth(w int) int {
	if m.w <= 0 {
		return w
	}
	minW := 16
	maxW := m.w - 20
	if maxW < minW {
		maxW = m.w - 10
	}
	if maxW < 8 {
		maxW = 8
	}
	if w < minW {
		w = minW
	}
	if w > maxW {
		w = maxW
	}
	if w < 8 {
		w = 8
	}
	return w
}

func (m *model) dividerX() int {
	return m.previewPaneX() - 1
}

func (m *model) onDivider(x, y int) bool {
	if y < 1 || y >= m.h-1 {
		return false
	}
	d := m.dividerX()
	return x == d || x == d+1
}

func (m *model) previewPaneX() int {
	return m.treeInnerWidth() + 2
}

func (m *model) ensureTreeVisible() {
	h := m.treeInnerHeight()
	if m.sel < m.treeScroll {
		m.treeScroll = m.sel
	}
	if m.sel >= m.treeScroll+h {
		m.treeScroll = m.sel - h + 1
	}
	if m.treeScroll < 0 {
		m.treeScroll = 0
	}
}

func (m *model) clampScroll() {
	if m.treeScroll < 0 {
		m.treeScroll = 0
	}
	m.ensureTreeVisible()
	if m.previewOffset < 0 {
		m.previewOffset = 0
	}
}

func (m *model) setStatus(s string) {
	m.status = s
	m.statusAt = time.Now()
}

func (m *model) View() string {
	if m.w <= 0 || m.h <= 0 {
		return "loading…"
	}
	if m.logOpen {
		return m.viewLog()
	}
	if m.confirmReset {
		box := m.st.overlay.Render("Reset baseline to the current files?\n\nThis clears all changes.\n\n[y] reset    [n] cancel")
		return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, box)
	}
	if m.settingsOpen {
		return overlayModal(m.baseView(), m.viewSettings(), m.w, m.h)
	}
	if m.helpOpen {
		return overlayModal(m.baseView(), m.viewHelp(), m.w, m.h)
	}
	return m.baseView()
}

func (m *model) baseView() string {
	if m.compact {
		return m.viewCompact()
	}
	return m.viewMain()
}

// overlayModal draws box over a faint version of base so theme changes stay
// visible while a modal is open.
func overlayModal(base, box string, width, height int) string {
	bg := normalizeCanvas(base, width, height)
	boxLines := strings.Split(box, "\n")
	boxW := 0
	for _, line := range boxLines {
		if w := ansi.StringWidth(line); w > boxW {
			boxW = w
		}
	}
	if boxW > width {
		boxW = width
	}
	boxH := len(boxLines)
	if boxH > height {
		boxH = height
		boxLines = boxLines[:boxH]
	}
	startX := (width - boxW) / 2
	if startX < 0 {
		startX = 0
	}
	startY := (height - boxH) / 2
	if startY < 0 {
		startY = 0
	}
	for i := 0; i < boxH; i++ {
		row := startY + i
		if row < 0 || row >= len(bg) {
			continue
		}
		boxLine := padToWidth(boxLines[i], boxW)
		left := padToWidth(ansi.Cut(bg[row], 0, startX), startX)
		rightWidth := width - startX - boxW
		if rightWidth < 0 {
			rightWidth = 0
		}
		right := padToWidth(ansi.Cut(bg[row], startX+boxW, width), rightWidth)
		bg[row] = applyDim(left) + "\x1b[0m" + boxLine + "\x1b[0m" + applyDim(right)
	}
	return strings.Join(bg, "\n")
}

func normalizeCanvas(base string, width, height int) []string {
	lines := strings.Split(base, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	for i, line := range lines {
		lines[i] = padToWidth(line, width)
	}
	return lines
}

func padToWidth(s string, width int) string {
	if width <= 0 {
		return ""
	}
	w := ansi.StringWidth(s)
	if w > width {
		return ansi.Truncate(s, width, "")
	}
	if w < width {
		return s + strings.Repeat(" ", width-w)
	}
	return s
}

// applyDim keeps existing colors while making the text faint. Every reset
// re-enables faint so nested styles do not cancel it.
func applyDim(s string) string {
	if s == "" {
		return s
	}
	s = strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m\x1b[2m")
	return "\x1b[2m" + s + "\x1b[0m"
}

func (m *model) renderHeader() string {
	header := m.st.title.Render("nowdiff") + "  " +
		m.st.dim.Render(sanitize.Text(m.view.Root))
	if m.view.Branch != "" {
		header += "  " + m.st.branch.Render("["+sanitize.Text(m.view.Branch)+"]")
	}
	header += "  " + m.st.dim.Render(sanitize.Text(m.view.BaselineLabel))
	if m.compact {
		header += "  " + m.st.warn.Render(fmt.Sprintf("[compact · %d files]", m.compactTotal))
	}
	if m.filter != "" {
		header += "  " + m.st.warn.Render("filter: "+sanitize.Text(m.filter))
	}
	return ansi.Truncate(header, m.w, "…")
}

func (m *model) viewMain() string {
	header := m.renderHeader()
	innerW := m.treeInnerWidth()
	innerH := m.treeInnerHeight()

	treeStyle := m.st.pane
	previewStyle := m.st.pane
	if m.focus == focusTree {
		treeStyle = m.st.paneFocused
	} else {
		previewStyle = m.st.paneFocused
	}

	left := buildPane(treeStyle, m.renderTree(innerW, innerH), innerW, innerH)
	rightW := m.w - innerW - 2
	if rightW < 12 {
		rightW = 12
	}
	right := buildPane(previewStyle, m.renderPreview(rightW-2, innerH), rightW-2, innerH)
	main := lipgloss.JoinHorizontal(lipgloss.Top, left, right)

	footer := m.renderFooter()
	view := lipgloss.JoinVertical(lipgloss.Left, header, main, footer)
	return view
}

func (m *model) viewCompact() string {
	header := m.renderHeader()
	innerW := m.w - 2
	if innerW < 8 {
		innerW = 8
	}
	innerH := m.treeInnerHeight()
	main := buildPane(m.st.paneFocused, m.renderCompact(innerW, innerH), innerW, innerH)
	footer := m.renderFooter()
	return lipgloss.JoinVertical(lipgloss.Left, header, main, footer)
}

func buildPane(st lipgloss.Style, content string, width, height int) string {
	lines := strings.Split(content, "\n")
	if len(lines) < height {
		pad := make([]string, height-len(lines))
		lines = append(lines, pad...)
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	for i, l := range lines {
		l = ansi.Truncate(l, width, "…")
		if w := ansi.StringWidth(l); w < width {
			l += strings.Repeat(" ", width-w)
		}
		lines[i] = l
	}
	return st.Width(width).Height(height).Render(strings.Join(lines, "\n"))
}

func (m *model) renderTree(width, height int) string {
	if width < 4 {
		width = 4
	}
	var lines []string
	if m.filtering {
		lines = append(lines, m.st.dim.Render("filter: ")+m.filterInput.View())
	}
	visible := height
	start := m.treeScroll
	end := start + visible
	if end > len(m.rows) {
		end = len(m.rows)
	}
	for i := start; i < end; i++ {
		r := m.rows[i]
		lines = append(lines, m.renderRow(r, i == m.sel, width))
	}
	if len(m.rows) == 0 {
		msg := "no changes yet"
		if m.filter != "" {
			msg = "no matches"
		}
		lines = append(lines, m.st.dim.Render(msg))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return strings.Join(lines, "\n")
}

func (m *model) renderRow(r row, selected bool, width int) string {
	indent := strings.Repeat("  ", r.depth)
	var line string
	if r.dir {
		marker := "▾ "
		if m.collapsed[r.path] {
			marker = "▸ "
		}
		count := ""
		if r.count > 0 {
			count = m.st.dim.Render(fmt.Sprintf(" (%d)", r.count))
		}
		name := m.st.dir.Render(sanitize.Text(r.name) + "/")
		line = indent + m.st.dim.Render(marker) + name + count
	} else {
		status := m.st.dim.Render("·")
		stats := ""
		if r.change != nil {
			status = m.st.statusStyle(r.change.Status).Render(string(r.change.Status))
			if r.change.Binary {
				if imageproto.IsImage(r.path) {
					stats = m.st.dim.Render(" img")
				} else {
					stats = m.st.dim.Render(" bin")
				}
			} else if r.change.StatsKnown && (r.change.Added != 0 || r.change.Deleted != 0) {
				stats = " " + m.st.added.Render(fmt.Sprintf("+%d", r.change.Added)) + " " +
					m.st.deleted.Render(fmt.Sprintf("-%d", r.change.Deleted))
			}
			if time.Since(r.change.LastChanged) < 3*time.Second {
				stats += m.st.recent.Render(" ●")
			}
		}
		nameStyle := m.st.base
		if r.change == nil {
			nameStyle = m.st.dim
		}
		line = indent + status + " " + nameStyle.Render(sanitize.Text(r.name)) + stats
	}
	if selected {
		line = ansi.Truncate(line, width, "…")
		line = m.st.selected.Width(width).Render(line)
	} else {
		line = ansi.Truncate(line, width, "…")
	}
	return line
}

func (m *model) renderPreview(width, height int) string {
	if m.preview.path == "" {
		return m.st.dim.Render("select a file to preview")
	}
	lines, total := m.preview.render(width, height, m.previewOffset, m.st)
	m.previewTotal = total
	return strings.Join(lines, "\n")
}

func (m *model) renderCompact(width, height int) string {
	if m.switching {
		return m.st.warn.Render("switching baseline…")
	}
	if len(m.compactState.lines) == 0 {
		msg := "no changes yet"
		if m.filter != "" {
			msg = "no matches"
		}
		return m.st.dim.Render(msg)
	}
	lines, _ := m.compactState.render(width, height, m.compactOffset, m.st)
	return strings.Join(lines, "\n")
}

func (m *model) renderFooter() string {
	if m.status != "" {
		m.footerHits = nil
		return m.st.dim.Render(ansi.Truncate(sanitize.Text(m.status), m.w, "…"))
	}

	statsText, statsWidth := m.footerStats()
	chips := []footerSegment{
		{text: "[s] settings", action: footerSettings},
		{text: "[?] help", action: footerHelp},
	}

	// Clickable chips on the left, then dim context hints. Stats stay pinned
	// right and are never dropped for hints.
	var left strings.Builder
	var hits []footerHit
	x := 0
	for i, chip := range chips {
		if i > 0 {
			left.WriteString("  ")
			x += 2
		}
		w := ansi.StringWidth(chip.text)
		left.WriteString(m.st.link.Render(chip.text))
		hits = append(hits, footerHit{x0: x, x1: x + w, action: chip.action})
		x += w
	}
	sep := "  │  "
	left.WriteString(m.st.sep.Render(sep))
	x += ansi.StringWidth(sep)

	remaining := m.w - statsWidth - 1 - x
	hints := strings.Join(m.footerHints(), " · ")
	if remaining > 0 && hints != "" {
		if ansi.StringWidth(hints) <= remaining {
			left.WriteString(m.st.dim.Render(hints))
			x += ansi.StringWidth(hints)
		} else if remaining >= 4 {
			hints = ansi.Truncate(hints, remaining, "…")
			left.WriteString(m.st.dim.Render(hints))
			x += ansi.StringWidth(hints)
		}
	}

	if x+1+statsWidth > m.w {
		m.footerHits = nil
		return m.st.dim.Render(ansi.Truncate(statsText, m.w, "…"))
	}

	m.footerHits = hits
	pad := m.w - x - statsWidth
	if pad < 1 {
		pad = 1
	}
	return left.String() + strings.Repeat(" ", pad) + statsText
}

func (m *model) footerStats() (string, int) {
	st := m.view.Stats
	items := []struct {
		letter string
		n      int
		style  lipgloss.Style
	}{
		{"M", st.Modified, m.st.statusStyle(core.StatusModified)},
		{"A", st.Added, m.st.statusStyle(core.StatusAdded)},
		{"D", st.Deleted, m.st.statusStyle(core.StatusDeleted)},
		{"R", st.Renamed, m.st.statusStyle(core.StatusRenamed)},
	}
	var b strings.Builder
	width := 0
	for i, it := range items {
		if i > 0 {
			b.WriteString(" ")
			width++
		}
		txt := fmt.Sprintf("%s%d", it.letter, it.n)
		b.WriteString(it.style.Render(txt))
		width += len(txt)
	}
	added := fmt.Sprintf("+%d", st.LinesAdded)
	deleted := fmt.Sprintf("-%d", st.LinesDeleted)
	b.WriteString("  ")
	b.WriteString(m.st.added.Render(added))
	b.WriteString(" ")
	b.WriteString(m.st.deleted.Render(deleted))
	width += 2 + len(added) + 1 + len(deleted)
	watch := "  " + m.view.WatchMode.String()
	b.WriteString(m.st.dim.Render(watch))
	width += len(watch)
	return b.String(), width
}

func (m *model) footerHints() []string {
	if m.compact {
		return []string{"j/k scroll", "g/G top/bottom", "c tree view", "q quit"}
	}
	if m.focus == focusPreview {
		return []string{"j/k scroll", "tab back", "d diff", "p file", "q quit"}
	}
	return []string{"j/k move", "enter open", "d diff", "/ filter", "q quit"}
}

func (m *model) viewHelp() string {
	lines := []string{
		m.st.title.Render("nowdiff — keys"),
		"",
		"  j / ↓        move down          k / ↑        move up",
		"  g / home     first              G / end      last",
		"  enter        expand / focus     ← / h        collapse / back",
		"  →            expand / preview   tab          switch pane",
		"  f            follow newest      a            show all files",
		"  t            cycle sort         d            unified / side-by-side",
		"  p            full file          c            compact view",
		"  s            settings           y            copy path",
		"  r            reset baseline     /            filter",
		"  l            event log          ?            close help",
		"  q            quit               drag divider resize sidebar",
		"",
		m.st.dim.Render(helpMeta(m.view)),
	}
	box := m.st.overlay.Render(strings.Join(lines, "\n"))
	return box
}

func helpMeta(v engine.View) string {
	meta := "Baseline: " + sanitize.Text(v.BaselineLabel)
	if v.Branch != "" {
		meta = "Branch: " + sanitize.Text(v.Branch) + "   " + meta
	}
	return meta + "   Watch: " + v.WatchMode.String()
}

func (m *model) viewLog() string {
	header := m.st.title.Render("event log") + "  " + m.st.dim.Render(fmt.Sprintf("%d events", len(m.view.Events)))
	var lines []string
	lines = append(lines, header, "")
	maxRows := m.h - 3
	if maxRows < 1 {
		maxRows = 1
	}
	events := m.view.Events
	start := len(events) - 1 - m.logOffset
	if start >= len(events) {
		start = len(events) - 1
	}
	for i := start; i >= 0 && len(lines) <= maxRows; i-- {
		ev := events[i]
		if ev.Status == 0 && ev.Note == "" {
			lines = append(lines, m.st.dim.Render("["+ev.Time.Format("15:04:05")+"] "+sanitize.Text(ev.Note)))
			continue
		}
		st := m.st.statusStyle(ev.Status)
		line := m.st.dim.Render("["+ev.Time.Format("15:04:05")+"] ") +
			st.Render(ev.Status.String()) + " " + sanitize.Text(ev.Path)
		if ev.OldPath != "" {
			line += m.st.dim.Render(" from " + sanitize.Text(ev.OldPath))
		}
		if ev.Note != "" {
			line += m.st.dim.Render("  [" + sanitize.Text(ev.Note) + "]")
		}
		if ev.Added != 0 || ev.Deleted != 0 {
			line += " " + m.st.added.Render(fmt.Sprintf("+%d", ev.Added)) +
				" " + m.st.deleted.Render(fmt.Sprintf("-%d", ev.Deleted))
		}
		lines = append(lines, ansi.Truncate(line, m.w, "…"))
	}
	lines = append(lines, "", m.st.dim.Render("esc/l close · j/k scroll"))
	return strings.Join(lines, "\n")
}

func parentPath(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return ""
	}
	return p[:i]
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

func sortName(mode int) string {
	switch mode {
	case 1:
		return "status"
	case 2:
		return "recent"
	default:
		return "path"
	}
}

func modeName(mode previewMode) string {
	switch mode {
	case modeSide:
		return "side-by-side"
	case modeFull:
		return "full file"
	default:
		return "unified diff"
	}
}

func previewModeFromString(s string) previewMode {
	switch s {
	case config.PreviewSide:
		return modeSide
	case config.PreviewFull:
		return modeFull
	default:
		return modeDiff
	}
}

func previewModeString(mode previewMode) string {
	switch mode {
	case modeSide:
		return config.PreviewSide
	case modeFull:
		return config.PreviewFull
	default:
		return config.PreviewDiff
	}
}

func (m *model) baselineLabel(git bool) string {
	if git {
		return "git HEAD"
	}
	return "since start"
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
