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
	recent      lipgloss.Style
	branch      lipgloss.Style
}

func newStyles(colors bool) styles {
	if !colors {
		lipgloss.SetColorProfile(0)
	}
	s := styles{
		base:        lipgloss.NewStyle(),
		dim:         lipgloss.NewStyle().Faint(true),
		bold:        lipgloss.NewStyle().Bold(true),
		title:       lipgloss.NewStyle().Bold(true),
		pane:        lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("240")),
		paneFocused: lipgloss.NewStyle().Border(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("62")),
		selected:    lipgloss.NewStyle().Background(lipgloss.Color("236")).Bold(true),
		dir:         lipgloss.NewStyle().Foreground(lipgloss.Color("39")),
		status: map[core.Status]lipgloss.Style{
			core.StatusModified: lipgloss.NewStyle().Foreground(lipgloss.Color("220")).Bold(true),
			core.StatusAdded:    lipgloss.NewStyle().Foreground(lipgloss.Color("78")).Bold(true),
			core.StatusDeleted:  lipgloss.NewStyle().Foreground(lipgloss.Color("203")).Bold(true),
			core.StatusRenamed:  lipgloss.NewStyle().Foreground(lipgloss.Color("75")).Bold(true),
		},
		added:     lipgloss.NewStyle().Foreground(lipgloss.Color("78")),
		deleted:   lipgloss.NewStyle().Foreground(lipgloss.Color("203")),
		context:   lipgloss.NewStyle().Foreground(lipgloss.Color("250")),
		lineNo:    lipgloss.NewStyle().Foreground(lipgloss.Color("240")),
		addedNo:   lipgloss.NewStyle().Foreground(lipgloss.Color("71")),
		deletedNo: lipgloss.NewStyle().Foreground(lipgloss.Color("167")),
		oldLine:   lipgloss.NewStyle().Foreground(lipgloss.Color("210")).Background(lipgloss.Color("52")),
		newLine:   lipgloss.NewStyle().Foreground(lipgloss.Color("120")).Background(lipgloss.Color("22")),
		oldNo:     lipgloss.NewStyle().Foreground(lipgloss.Color("167")),
		newNo:     lipgloss.NewStyle().Foreground(lipgloss.Color("71")),
		sep:       lipgloss.NewStyle().Foreground(lipgloss.Color("240")),
		err:       lipgloss.NewStyle().Foreground(lipgloss.Color("203")).Bold(true),
		warn:      lipgloss.NewStyle().Foreground(lipgloss.Color("220")),
		overlay:   lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("62")).Padding(0, 1),
		recent:    lipgloss.NewStyle().Foreground(lipgloss.Color("214")),
		branch:    lipgloss.NewStyle().Foreground(lipgloss.Color("75")).Bold(true),
	}
	return s
}

func (s styles) statusStyle(st core.Status) lipgloss.Style {
	if v, ok := s.status[st]; ok {
		return v
	}
	return s.dim
}
