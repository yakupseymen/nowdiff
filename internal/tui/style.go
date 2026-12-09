package tui

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/yakupseymen/nowdiff/internal/core"
)

type styles struct {
	base        lipgloss.Style
	dim         lipgloss.Style
	bold        lipgloss.Style
	title       lipgloss.Style
	pane        lipgloss.Style
	paneFocused lipgloss.Style
	selected    lipgloss.Style
	dir         lipgloss.Style
	status      map[core.Status]lipgloss.Style
	added       lipgloss.Style
	deleted     lipgloss.Style
	context     lipgloss.Style
	lineNo      lipgloss.Style
	addedNo     lipgloss.Style
	deletedNo   lipgloss.Style
	oldLine     lipgloss.Style
	newLine     lipgloss.Style
	oldNo       lipgloss.Style
	newNo       lipgloss.Style
	sep         lipgloss.Style
	err         lipgloss.Style
	warn        lipgloss.Style
	overlay     lipgloss.Style
	link        lipgloss.Style
	recent      lipgloss.Style
	branch      lipgloss.Style

	addedBG   string
	deletedBG string
}

func newStyles(colors bool, th theme) styles {
	if !colors {
		lipgloss.SetColorProfile(0)
	}
	return styles{
		base:        lipgloss.NewStyle(),
		dim:         lipgloss.NewStyle().Faint(true),
		bold:        lipgloss.NewStyle().Bold(true),
		title:       lipgloss.NewStyle().Bold(true),
		pane:        lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(color(th.border)),
		paneFocused: lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(color(th.focused)),
		selected:    lipgloss.NewStyle().Background(color(th.selectedBG)).Bold(true),
		dir:         lipgloss.NewStyle().Foreground(color(th.dir)),
		status: map[core.Status]lipgloss.Style{
			core.StatusModified: lipgloss.NewStyle().Foreground(color(th.modified)).Bold(true),
			core.StatusAdded:    lipgloss.NewStyle().Foreground(color(th.added)).Bold(true),
			core.StatusDeleted:  lipgloss.NewStyle().Foreground(color(th.deleted)).Bold(true),
			core.StatusRenamed:  lipgloss.NewStyle().Foreground(color(th.renamed)).Bold(true),
		},
		added:     lipgloss.NewStyle().Foreground(color(th.addedLine)),
		deleted:   lipgloss.NewStyle().Foreground(color(th.deletedLine)),
		context:   lipgloss.NewStyle().Foreground(color(th.context)),
		lineNo:    lipgloss.NewStyle().Foreground(color(th.lineNo)),
		addedNo:   lipgloss.NewStyle().Foreground(color(th.addedNo)),
		deletedNo: lipgloss.NewStyle().Foreground(color(th.deletedNo)),
		oldLine:   lipgloss.NewStyle().Foreground(color(th.oldLineFG)).Background(color(th.oldLineBG)),
		newLine:   lipgloss.NewStyle().Foreground(color(th.newLineFG)).Background(color(th.newLineBG)),
		oldNo:     lipgloss.NewStyle().Foreground(color(th.deletedNo)),
		newNo:     lipgloss.NewStyle().Foreground(color(th.addedNo)),
		sep:       lipgloss.NewStyle().Foreground(color(th.sep)),
		err:       lipgloss.NewStyle().Foreground(color(th.err)).Bold(true),
		warn:      lipgloss.NewStyle().Foreground(color(th.warn)),
		overlay:   lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(color(th.overlay)).BorderBackground(color(th.modalBG)).Background(color(th.modalBG)).Padding(1, 1),
		link:      lipgloss.NewStyle().Foreground(color(th.focused)).Bold(true),
		recent:    lipgloss.NewStyle().Foreground(color(th.recent)),
		branch:    lipgloss.NewStyle().Foreground(color(th.branch)).Bold(true),
		addedBG:   bgANSI(th.addedBG),
		deletedBG: bgANSI(th.deletedBG),
	}
}

func (s styles) statusStyle(st core.Status) lipgloss.Style {
	if v, ok := s.status[st]; ok {
		return v
	}
	return s.dim
}
