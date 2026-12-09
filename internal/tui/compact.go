package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/yakupseymen/nowdiff/internal/core"
	"github.com/yakupseymen/nowdiff/internal/diff"
	"github.com/yakupseymen/nowdiff/internal/engine"
	"github.com/yakupseymen/nowdiff/internal/imageproto"
	"github.com/yakupseymen/nowdiff/internal/preview"
	"github.com/yakupseymen/nowdiff/internal/sanitize"
	"github.com/yakupseymen/nowdiff/internal/snapshot"
)

const (
	compactContext      = 3
	maxCompactSections  = 300
	maxCompactLines     = 12000
	compactTruncatedMsg = "compact view truncated"
)

type contentReader interface {
	BaselineContent(string) ([]byte, error)
	CurrentContent(string) ([]byte, error)
}

type compactLineKind byte

const (
	compactCardTop compactLineKind = 't'
	compactHeader  compactLineKind = 'h'
	compactSpacer  compactLineKind = 's'
	compactDiff    compactLineKind = 'd'
	compactNote    compactLineKind = 'n'
	compactCardEnd compactLineKind = 'e'
	compactBlank   compactLineKind = 'b'
	compactNotice  compactLineKind = '!'
)

type compactLine struct {
	kind    compactLineKind
	section int
	line    diff.Line
	text    string
}

type compactSection struct {
	change core.Change
}

type compactState struct {
	sections  []compactSection
	lines     []compactLine
	numWidth  int
	total     int
	loading   bool
	truncated bool
	err       string
	key       string
}

type compactMsg struct {
	gen   int
	state compactState
}

func compactKey(changes []core.Change, themeName string, context int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%d\n", themeName, context)
	for _, c := range changes {
		fmt.Fprintf(&b, "%s|%c|%s|%s|%s\n", c.Path, c.Status, c.OldPath, c.BaselineHash, c.CurrentHash)
	}
	return b.String()
}

func loadCompact(sess *engine.Session, changes []core.Change, themeName string, context, gen int) tea.Cmd {
	return func() tea.Msg {
		st := buildCompact(sess, changes, context)
		st.key = compactKey(changes, themeName, context)
		return compactMsg{gen: gen, state: st}
	}
}

func buildCompact(reader contentReader, changes []core.Change, context int) compactState {
	st := compactState{numWidth: 3, total: len(changes)}
	for _, c := range changes {
		if len(st.sections) >= maxCompactSections || len(st.lines) >= maxCompactLines {
			st.truncated = true
			break
		}
		idx := len(st.sections)
		st.sections = append(st.sections, compactSection{change: c})
		if idx > 0 {
			st.lines = append(st.lines, compactLine{kind: compactBlank})
		}
		st.lines = append(st.lines, compactLine{kind: compactCardTop, section: idx})
		st.lines = append(st.lines, compactLine{kind: compactHeader, section: idx})
		st.lines = append(st.lines, compactLine{kind: compactSpacer, section: idx})

		note := ""
		var lines []diff.Line
		switch {
		case c.Binary:
			note = compactBinaryNote(c)
		case c.Status == core.StatusRenamed && c.BaselineHash != "" && c.BaselineHash == c.CurrentHash:
			note = "renamed without content changes"
		default:
			basePath := c.Path
			if c.OldPath != "" {
				basePath = c.OldPath
			}
			var base, cur []byte
			if c.BaselineOK {
				if data, err := reader.BaselineContent(basePath); err == nil {
					base = data
				} else {
					note = "baseline content unavailable"
				}
			}
			if c.CurrentOK {
				if data, err := reader.CurrentContent(c.Path); err == nil {
					cur = data
				} else {
					note = "cannot read file"
				}
			}
			if len(base) > 0 && snapshot.LooksBinary(base[:min(len(base), 8192)]) ||
				len(cur) > 0 && snapshot.LooksBinary(cur[:min(len(cur), 8192)]) {
				note = "binary file"
				break
			}
			baseText, _ := preview.Format(basePath, snapshot.DecodeText(base))
			curText, _ := preview.Format(c.Path, snapshot.DecodeText(cur))
			switch c.Status {
			case core.StatusAdded:
				lines = allLines(curText, '+')
			case core.StatusDeleted:
				lines = allLines(baseText, '-')
			case core.StatusRenamed:
				lines = diff.Hunks(diff.Unified(baseText, curText), context)
			default:
				lines = diff.Hunks(diff.Unified(baseText, curText), context)
			}
			if len(lines) == 0 && note == "" {
				note = "no content changes"
			}
		}

		if note != "" {
			st.lines = append(st.lines, compactLine{kind: compactNote, section: idx, text: note})
		} else {
			remaining := maxCompactLines - len(st.lines)
			if len(lines) > remaining {
				lines = lines[:remaining]
				st.truncated = true
			}
			for _, l := range lines {
				if n := digits(l.OldNo); n > st.numWidth {
					st.numWidth = n
				}
				if n := digits(l.NewNo); n > st.numWidth {
					st.numWidth = n
				}
				st.lines = append(st.lines, compactLine{kind: compactDiff, section: idx, line: l})
			}
		}
		st.lines = append(st.lines, compactLine{kind: compactCardEnd, section: idx})
	}
	if st.truncated {
		st.lines = append(st.lines, compactLine{kind: compactNotice, text: compactTruncatedMsg})
	}
	return st
}

func compactBinaryNote(c core.Change) string {
	kind := "binary"
	if imageproto.IsImage(c.Path) {
		kind = "image"
	}
	return fmt.Sprintf("%s · %s", kind, humanSize(c.Size))
}

func (s compactState) render(width, height, offset int, st styles) ([]string, int) {
	if width < 8 {
		width = 8
	}
	if height < 1 {
		height = 1
	}
	total := len(s.lines)
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := offset + height
	if end > total {
		end = total
	}
	out := make([]string, 0, end-offset)
	for _, l := range s.lines[offset:end] {
		switch l.kind {
		case compactCardTop:
			out = append(out, compactCardRule(width, true, st))
		case compactCardEnd:
			out = append(out, compactCardRule(width, false, st))
		case compactBlank:
			out = append(out, "")
		case compactHeader:
			out = append(out, compactCardLine(s.renderHeader(l.section, width-4, st), width, st))
		case compactSpacer:
			out = append(out, compactCardLine("", width, st))
		case compactNote:
			out = append(out, compactCardLine(st.dim.Render(sanitize.Text(l.text)), width, st))
		case compactNotice:
			out = append(out, st.dim.Render(ansi.Truncate(sanitize.Text(l.text), width, "…")))
		case compactDiff:
			content := renderCompactDiff(l.line, width-4, s.numWidth, st)
			out = append(out, compactCardLine(content, width, st))
		default:
			out = append(out, "")
		}
	}
	return out, total
}

func compactCardRule(width int, top bool, st styles) string {
	if width < 4 {
		width = 4
	}
	left, right := "╰", "╯"
	if top {
		left, right = "╭", "╮"
	}
	return st.sep.Render(left + strings.Repeat("─", width-2) + right)
}

func compactCardLine(content string, width int, st styles) string {
	inner := width - 4
	if inner < 1 {
		inner = 1
	}
	content = ansi.Truncate(content, inner, "…")
	if w := ansi.StringWidth(content); w < inner {
		content += strings.Repeat(" ", inner-w)
	}
	border := st.sep.Render("│")
	return border + " " + content + " " + border
}

func (s compactState) renderHeader(section, inner int, st styles) string {
	if section < 0 || section >= len(s.sections) {
		return ""
	}
	c := s.sections[section].change
	counter := st.branch.Render(fmt.Sprintf("%d/%d", section+1, s.total))
	status := st.statusStyle(c.Status).Render(string(c.Status))
	name := st.bold.Render(sanitize.Text(c.Path))
	meta := make([]string, 0, 3)
	if c.Status == core.StatusRenamed && c.OldPath != "" {
		meta = append(meta, "from "+sanitize.Text(c.OldPath))
	}
	if c.Binary {
		if imageproto.IsImage(c.Path) {
			meta = append(meta, "image")
		} else {
			meta = append(meta, "binary")
		}
	} else if c.StatsKnown && (c.Added != 0 || c.Deleted != 0) {
		meta = append(meta, fmt.Sprintf("+%d -%d", c.Added, c.Deleted))
	}
	meta = append(meta, humanSize(c.Size))
	left := counter + "  " + status + " " + name
	right := st.dim.Render(strings.Join(meta, "  "))
	leftW := ansi.StringWidth(left)
	rightW := ansi.StringWidth(right)
	if leftW+2+rightW <= inner {
		return left + strings.Repeat(" ", inner-leftW-rightW) + right
	}
	return left
}

func renderCompactDiff(l diff.Line, width, numWidth int, st styles) string {
	if l.Kind == diff.LineGap {
		return st.dim.Render(ansi.Truncate(sanitize.Text(l.Text), width, "…"))
	}
	if l.Kind == diff.LineHunk {
		return st.sep.Render(ansi.Truncate(l.Text, width, "…"))
	}
	oldNo := strings.Repeat(" ", numWidth)
	newNo := strings.Repeat(" ", numWidth)
	if l.OldNo > 0 {
		oldNo = fmt.Sprintf("%*d", numWidth, l.OldNo)
	}
	if l.NewNo > 0 {
		newNo = fmt.Sprintf("%*d", numWidth, l.NewNo)
	}
	var noStyle lipgloss.Style
	switch l.Kind {
	case '+':
		noStyle = st.addedNo
	case '-':
		noStyle = st.deletedNo
	default:
		noStyle = st.lineNo
	}
	prefix := noStyle.Render(oldNo) + " " + noStyle.Render(newNo) + " "
	textWidth := width - (numWidth*2 + 4)
	if textWidth < 4 {
		textWidth = 4
	}
	text := cleanLine(l.Text)
	var body string
	switch l.Kind {
	case '+':
		body = st.added.Render("+ " + ansi.Truncate(text, textWidth-2, "…"))
	case '-':
		body = st.deleted.Render("- " + ansi.Truncate(text, textWidth-2, "…"))
	default:
		body = st.context.Render("  " + ansi.Truncate(text, textWidth-2, "…"))
	}
	return prefix + body
}
