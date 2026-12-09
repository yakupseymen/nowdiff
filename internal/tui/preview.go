package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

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

const maxPreviewLines = 4000

type previewMode int

const (
	modeDiff previewMode = iota
	modeSide
	modeFull
)

type previewState struct {
	path       string
	change     *core.Change
	mode       previewMode
	unified    []diff.Line
	sbs        []diff.Row
	fullLines  []diff.Line
	header     string
	binary     bool
	binaryInfo string
	err        string
	loading    bool
	truncated  bool
	empty      bool
	key        string

	highlighted bool
	oldHL       []string
	newHL       []string
	formatted   string
	markdown    bool
	markdownLn  []string

	image      bool
	imageInfo  string
	imageLines []string
}

type previewMsg struct {
	gen   int
	state previewState
}

func previewKey(path string, c *core.Change, mode previewMode, width, height int, highlight bool, themeName string) string {
	status := byte(0)
	base, cur := "", ""
	if c != nil {
		status = byte(c.Status)
		base, cur = c.BaselineHash, c.CurrentHash
	}
	return fmt.Sprintf("%s|%c|%d|%s|%s|%dx%d|%t|%s", path, status, mode, base, cur, width, height, highlight, themeName)
}

func loadPreview(sess *engine.Session, path string, c *core.Change, mode previewMode, gen, width, height int, highlight bool, themeName string) tea.Cmd {
	return func() tea.Msg {
		th := themeByName(themeName)
		st := previewState{
			path:   path,
			change: cloneChange(c),
			mode:   mode,
			key:    previewKey(path, c, mode, width, height, highlight, th.name),
		}
		st.header = previewHeader(st)
		if path == "" {
			return previewMsg{gen: gen, state: st}
		}
		basePath := path
		if c != nil && c.OldPath != "" {
			basePath = c.OldPath
		}

		if imageproto.IsImage(path) {
			data := readImageBytes(sess, path, basePath, c)
			cellsH := height - 2
			if cellsH < 1 {
				cellsH = 1
			}
			lines, info, err := imageproto.Render(data, path, width, cellsH, highlight)
			st.image = true
			st.imageInfo = formatImageInfo(info)
			st.imageLines = lines
			if err != nil {
				st.err = "image: " + err.Error()
			}
			return previewMsg{gen: gen, state: st}
		}

		if c != nil && c.Binary {
			st.binary = true
			st.binaryInfo = binaryDetails(c)
			return previewMsg{gen: gen, state: st}
		}

		var base, cur []byte
		var baseErr, curErr error
		if c == nil || c.BaselineOK {
			base, baseErr = sess.BaselineContent(basePath)
		}
		if c == nil || c.CurrentOK {
			cur, curErr = sess.CurrentContent(path)
		}
		if c != nil && c.CurrentOK && curErr != nil {
			st.err = "cannot read file: " + curErr.Error()
			return previewMsg{gen: gen, state: st}
		}
		if c != nil && c.BaselineOK && baseErr != nil {
			// Fall back to showing the current file with a note.
			st.err = "baseline content unavailable: " + baseErr.Error()
		}

		baseText, _ := preview.Format(basePath, snapshot.DecodeText(base))
		curText, curKind := preview.Format(path, snapshot.DecodeText(cur))
		st.formatted = curKind
		st.markdown = curKind == "markdown"
		if len(base) > 0 && snapshot.LooksBinary(base[:min(len(base), 8192)]) ||
			len(cur) > 0 && snapshot.LooksBinary(cur[:min(len(cur), 8192)]) {
			st.binary = true
			st.binaryInfo = fmt.Sprintf("binary file · %s", humanSize(maxInt64(changeSize(c), 0)))
			return previewMsg{gen: gen, state: st}
		}
		if highlight && !(st.markdown && mode == modeFull) {
			st.oldHL = preview.Highlight(basePath, baseText, true, th.chroma)
			st.newHL = preview.Highlight(path, curText, true, th.chroma)
			st.highlighted = len(st.oldHL) > 0 || len(st.newHL) > 0
		}

		switch mode {
		case modeFull:
			data := curText
			if c != nil && !c.CurrentOK {
				data = baseText
			}
			st.fullLines, st.truncated = fullFile(data)
			if st.markdown && highlight {
				st.markdownLn = preview.Markdown(data)
			}
			if len(st.fullLines) == 0 && len(data) == 0 {
				st.empty = true
			}
		default:
			var lines []diff.Line
			var sbs []diff.Row
			status := core.StatusModified
			if c != nil {
				status = c.Status
			}
			switch status {
			case core.StatusAdded:
				lines = allLines(curText, '+')
				sbs = allRows(curText, '+')
			case core.StatusDeleted:
				lines = allLines(baseText, '-')
				sbs = allRows(baseText, '-')
			case core.StatusRenamed:
				if c != nil && c.BaselineHash != "" && c.BaselineHash == c.CurrentHash {
					// Rename without content changes: show the file.
					lines = allLines(curText, ' ')
					sbs = allRows(curText, ' ')
				} else {
					lines = diff.Unified(baseText, curText)
					sbs = diff.SideBySide(baseText, curText)
				}
			default:
				if c == nil {
					lines = allLines(curText, ' ')
					sbs = allRows(curText, ' ')
				} else if st.err != "" {
					lines = allLines(curText, ' ')
					sbs = allRows(curText, ' ')
				} else {
					lines = diff.Unified(baseText, curText)
					sbs = diff.SideBySide(baseText, curText)
				}
			}
			if len(lines) > maxPreviewLines {
				lines = lines[:maxPreviewLines]
				st.truncated = true
			}
			if len(sbs) > maxPreviewLines {
				sbs = sbs[:maxPreviewLines]
				st.truncated = true
			}
			st.unified = lines
			st.sbs = sbs
			if len(lines) == 0 {
				st.empty = true
			}
		}
		return previewMsg{gen: gen, state: st}
	}
}

func changeSize(c *core.Change) int64 {
	if c == nil {
		return 0
	}
	return c.Size
}

func readImageBytes(sess *engine.Session, path, basePath string, c *core.Change) []byte {
	const maxImage = 32 << 20
	if c == nil || c.CurrentOK {
		abs := filepath.Join(sess.Root(), filepath.FromSlash(path))
		if info, err := os.Stat(abs); err == nil && info.Size() <= maxImage {
			if data, err := os.ReadFile(abs); err == nil {
				return data
			}
		}
	}
	if c == nil || c.BaselineOK {
		if data, err := sess.BaselineContent(basePath); err == nil && len(data) <= maxImage {
			return data
		}
	}
	return nil
}

func formatImageInfo(info imageproto.Info) string {
	if info.Format == "" {
		return "image"
	}
	return fmt.Sprintf("%s · %d×%d · %s", strings.ToUpper(info.Format), info.Width, info.Height, humanSize(info.Bytes))
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func cloneChange(c *core.Change) *core.Change {
	if c == nil {
		return nil
	}
	cp := *c
	return &cp
}

func allLines(data []byte, kind byte) []diff.Line {
	lines := diff.SplitLines(data)
	out := make([]diff.Line, 0, len(lines))
	for i, l := range lines {
		line := diff.Line{Kind: kind, Text: l}
		if kind == '+' {
			line.NewNo = i + 1
		} else if kind == '-' {
			line.OldNo = i + 1
		} else {
			line.OldNo = i + 1
			line.NewNo = i + 1
		}
		out = append(out, line)
	}
	return out
}

func allRows(data []byte, kind byte) []diff.Row {
	lines := diff.SplitLines(data)
	out := make([]diff.Row, 0, len(lines))
	for i, l := range lines {
		r := diff.Row{Kind: kind}
		if kind == '+' {
			r.NewNo = i + 1
			r.New = l
		} else if kind == '-' {
			r.OldNo = i + 1
			r.Old = l
		} else {
			r.OldNo = i + 1
			r.NewNo = i + 1
			r.Old = l
			r.New = l
		}
		out = append(out, r)
	}
	return out
}

func fullFile(data []byte) ([]diff.Line, bool) {
	lines := diff.SplitLines(data)
	truncated := false
	if len(lines) > maxPreviewLines {
		lines = lines[:maxPreviewLines]
		truncated = true
	}
	out := make([]diff.Line, 0, len(lines))
	for i, l := range lines {
		out = append(out, diff.Line{Kind: ' ', Text: l, OldNo: i + 1, NewNo: i + 1})
	}
	return out, truncated
}

func previewHeader(st previewState) string {
	c := st.change
	if c == nil {
		return sanitize.Text(st.path)
	}
	parts := []string{sanitize.Text(st.path)}
	if c.Status == core.StatusRenamed && c.OldPath != "" {
		parts = append(parts, "from "+sanitize.Text(c.OldPath))
	}
	if c.Binary {
		if imageproto.IsImage(st.path) {
			parts = append(parts, "image")
		} else {
			parts = append(parts, "binary")
		}
	} else if c.StatsKnown {
		parts = append(parts, fmt.Sprintf("+%d -%d", c.Added, c.Deleted))
	}
	parts = append(parts, humanSize(c.Size))
	return strings.Join(parts, "  ")
}

func binaryDetails(c *core.Change) string {
	hash := c.CurrentHash
	if hash == "" {
		hash = c.BaselineHash
	}
	if len(hash) > 16 {
		hash = hash[:16]
	}
	name := filepath.Ext(c.Path)
	if name == "" {
		name = "unknown"
	}
	return fmt.Sprintf("%s · %s · sha256 %s", sanitize.Text(strings.TrimPrefix(name, ".")), humanSize(c.Size), hash)
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// render returns the visible preview lines and the total number of lines.
func (p previewState) render(width, height, offset int, st styles) ([]string, int) {
	if width < 8 {
		width = 8
	}
	if height < 1 {
		height = 1
	}
	head := st.title.Render(p.header)
	if p.change != nil {
		head = st.statusStyle(p.change.Status).Render(string(p.change.Status)) + " " + head
		if !p.change.LastChanged.IsZero() {
			if age := time.Since(p.change.LastChanged); age < time.Minute {
				label := "just now"
				if age >= time.Second {
					label = ageText(age) + " ago"
				}
				head += "  " + st.recent.Render(label)
			}
		}
	}
	if p.formatted != "" {
		head += "  " + st.dim.Render("["+p.formatted+"]")
	}
	head = ansi.Truncate(head, width, "…")
	bodyHeight := height - 1
	if bodyHeight < 0 {
		bodyHeight = 0
	}

	var body []string
	switch {
	case p.err != "":
		body = append(body, st.err.Render(sanitize.Text(p.err)))
	case p.image:
		body = append(body, st.dim.Render(p.imageInfo))
		if len(p.imageLines) == 0 {
			body = append(body, st.warn.Render("image preview requires color output"))
		} else {
			body = append(body, p.imageLines...)
		}
		visible := fitLines(body, width, bodyHeight, offset)
		return append([]string{head}, visible...), len(body)
	case p.binary:
		body = append(body, st.warn.Render("binary file"))
		body = append(body, st.dim.Render(p.binaryInfo))
		visible := fitLines(body, width, bodyHeight, offset)
		return append([]string{head}, visible...), len(body)
	case p.mode == modeFull:
		body = append(body, p.renderFull(width, st)...)
	default:
		if p.mode == modeSide {
			body = append(body, p.renderSide(width, st)...)
		} else {
			body = append(body, p.renderUnified(width, st)...)
		}
	}
	if p.empty {
		body = append(body, st.dim.Render("(empty)"))
	}
	if p.truncated {
		body = append(body, st.warn.Render(fmt.Sprintf("… preview truncated at %d lines", maxPreviewLines)))
	}
	visible := fitLines(body, width, bodyHeight, offset)
	return append([]string{head}, visible...), len(body)
}

func fitLines(lines []string, width, height, offset int) []string {
	if offset < 0 {
		offset = 0
	}
	if offset > len(lines) {
		offset = len(lines)
	}
	end := offset + height
	if end > len(lines) {
		end = len(lines)
	}
	out := make([]string, 0, end-offset)
	for _, l := range lines[offset:end] {
		out = append(out, ansi.Truncate(l, width, "…"))
	}
	return out
}

func (p previewState) renderUnified(width int, st styles) []string {
	if len(p.unified) == 0 {
		return nil
	}
	numWidth := 3
	for _, l := range p.unified {
		if n := digits(l.OldNo); n > numWidth {
			numWidth = n
		}
		if n := digits(l.NewNo); n > numWidth {
			numWidth = n
		}
	}
	prefixWidth := numWidth*2 + 4
	textWidth := width - prefixWidth
	if textWidth < 4 {
		textWidth = 4
	}
	out := make([]string, 0, len(p.unified))
	for _, l := range p.unified {
		oldNo, newNo := "", ""
		if l.OldNo > 0 {
			oldNo = fmt.Sprintf("%*d", numWidth, l.OldNo)
		} else {
			oldNo = strings.Repeat(" ", numWidth)
		}
		if l.NewNo > 0 {
			newNo = fmt.Sprintf("%*d", numWidth, l.NewNo)
		} else {
			newNo = strings.Repeat(" ", numWidth)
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
		text := cleanLine(l.Text)
		hl := ""
		if p.highlighted {
			if l.Kind == '-' {
				hl = hlAt(p.oldHL, l.OldNo)
			} else {
				hl = hlAt(p.newHL, l.NewNo)
			}
		}
		var styled string
		switch l.Kind {
		case '+':
			if hl != "" {
				styled = "+ " + applyBG(ansi.Truncate(hl, textWidth-2, "…"), st.addedBG)
			} else {
				styled = st.added.Render("+ " + ansi.Truncate(text, textWidth-2, "…"))
			}
		case '-':
			if hl != "" {
				styled = "- " + applyBG(ansi.Truncate(hl, textWidth-2, "…"), st.deletedBG)
			} else {
				styled = st.deleted.Render("- " + ansi.Truncate(text, textWidth-2, "…"))
			}
		default:
			if hl != "" {
				styled = "  " + ansi.Truncate(hl, textWidth-2, "…")
			} else {
				styled = st.context.Render("  " + ansi.Truncate(text, textWidth-2, "…"))
			}
		}
		out = append(out, prefix+styled)
	}
	return out
}

func (p previewState) renderSide(width int, st styles) []string {
	if len(p.sbs) == 0 {
		return nil
	}
	leftW := (width - 3) / 2
	if leftW < 6 {
		leftW = 6
	}
	rightW := width - leftW - 3
	if rightW < 6 {
		rightW = 6
	}
	numWidth := 3
	for _, r := range p.sbs {
		if n := digits(r.OldNo); n > numWidth {
			numWidth = n
		}
		if n := digits(r.NewNo); n > numWidth {
			numWidth = n
		}
	}
	cellWidth := leftW - numWidth - 2
	if cellWidth < 4 {
		cellWidth = 4
	}
	sep := st.sep.Render(" │ ")
	out := make([]string, 0, len(p.sbs))
	for _, r := range p.sbs {
		leftNo := strings.Repeat(" ", numWidth)
		rightNo := strings.Repeat(" ", numWidth)
		if r.OldNo > 0 {
			leftNo = fmt.Sprintf("%*d", numWidth, r.OldNo)
		}
		if r.NewNo > 0 {
			rightNo = fmt.Sprintf("%*d", numWidth, r.NewNo)
		}
		var leftText, rightText string
		var leftHL, rightHL string
		if p.highlighted {
			leftHL = hlAt(p.oldHL, r.OldNo)
			rightHL = hlAt(p.newHL, r.NewNo)
		}
		switch r.Kind {
		case '~':
			if leftHL != "" {
				leftText = " " + applyBG(ansi.Truncate(leftHL, cellWidth-1, "…"), st.deletedBG)
			} else {
				leftText = st.oldLine.Render(" " + ansi.Truncate(cleanLine(r.Old), cellWidth-1, "…"))
			}
			if rightHL != "" {
				rightText = " " + applyBG(ansi.Truncate(rightHL, cellWidth-1, "…"), st.addedBG)
			} else {
				rightText = st.newLine.Render(" " + ansi.Truncate(cleanLine(r.New), cellWidth-1, "…"))
			}
		case '-':
			if leftHL != "" {
				leftText = " " + applyBG(ansi.Truncate(leftHL, cellWidth-1, "…"), st.deletedBG)
			} else {
				leftText = st.deleted.Render(" " + ansi.Truncate(cleanLine(r.Old), cellWidth-1, "…"))
			}
			rightText = strings.Repeat(" ", cellWidth)
		case '+':
			leftText = strings.Repeat(" ", cellWidth)
			if rightHL != "" {
				rightText = " " + applyBG(ansi.Truncate(rightHL, cellWidth-1, "…"), st.addedBG)
			} else {
				rightText = st.added.Render(" " + ansi.Truncate(cleanLine(r.New), cellWidth-1, "…"))
			}
		default:
			if leftHL != "" {
				leftText = " " + ansi.Truncate(leftHL, cellWidth-1, "…")
			} else {
				leftText = st.context.Render(" " + ansi.Truncate(cleanLine(r.Old), cellWidth-1, "…"))
			}
			if rightHL != "" {
				rightText = " " + ansi.Truncate(rightHL, cellWidth-1, "…")
			} else {
				rightText = st.context.Render(" " + ansi.Truncate(cleanLine(r.New), cellWidth-1, "…"))
			}
		}
		left := st.oldNo.Render(leftNo) + " " + leftText
		right := st.newNo.Render(rightNo) + " " + rightText
		left = padANSI(ansi.Truncate(left, leftW, "…"), leftW)
		right = padANSI(ansi.Truncate(right, rightW, "…"), rightW)
		out = append(out, left+sep+right)
	}
	return out
}

func padANSI(s string, w int) string {
	if n := ansi.StringWidth(s); n < w {
		return s + strings.Repeat(" ", w-n)
	}
	return s
}

func (p previewState) renderFull(width int, st styles) []string {
	if len(p.fullLines) == 0 {
		return nil
	}
	numWidth := 3
	for _, l := range p.fullLines {
		if n := digits(l.NewNo); n > numWidth {
			numWidth = n
		}
	}
	textWidth := width - numWidth - 2
	if textWidth < 4 {
		textWidth = 4
	}
	out := make([]string, 0, len(p.fullLines))
	src := p.newHL
	if p.change != nil && !p.change.CurrentOK {
		src = p.oldHL
	}
	for i, l := range p.fullLines {
		no := fmt.Sprintf("%*d", numWidth, l.NewNo)
		if p.markdown && i < len(p.markdownLn) {
			out = append(out, st.lineNo.Render(no)+" "+ansi.Truncate(p.markdownLn[i], textWidth, "…"))
			continue
		}
		text := ""
		if p.highlighted {
			text = hlAt(src, l.NewNo)
		}
		if text != "" {
			out = append(out, st.lineNo.Render(no)+" "+ansi.Truncate(text, textWidth, "…"))
			continue
		}
		out = append(out, st.lineNo.Render(no)+" "+st.context.Render(ansi.Truncate(cleanLine(l.Text), textWidth, "…")))
	}
	return out
}

func hlAt(lines []string, n int) string {
	if n <= 0 || n > len(lines) {
		return ""
	}
	return lines[n-1]
}

// applyBG keeps token foreground colors while adding a line background. Every
// SGR reset emitted by the syntax highlighter re-applies the background.
func applyBG(s, bg string) string {
	if s == "" || bg == "" {
		return s
	}
	s = strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+bg)
	return bg + s + "\x1b[0m"
}

func cleanLine(s string) string {
	s = strings.TrimSuffix(s, "\n")
	s = strings.TrimSuffix(s, "\r")
	s = strings.ReplaceAll(s, "\t", "    ")
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\r':
			continue
		case r < 0x20:
			b.WriteRune('·')
		case r == 0x7f:
			b.WriteRune('·')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func digits(n int) int {
	if n <= 0 {
		return 1
	}
	d := 0
	for n > 0 {
		n /= 10
		d++
	}
	return d
}

func ageText(d time.Duration) string {
	if d < time.Second {
		return "now"
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh", int(d.Hours()))
}
