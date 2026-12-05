package preview

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/yakupseymen/nowdiff/internal/diff"
	"github.com/yakupseymen/nowdiff/internal/sanitize"
)

// Markdown renders Markdown into ANSI styled lines that map one-to-one to the
// source lines. Keeping the line count stable means the preview can still show
// line numbers and scroll predictably.
func Markdown(data []byte) []string {
	lines := diff.SplitLines(data)
	if len(lines) == 0 {
		return nil
	}
	out := make([]string, 0, len(lines))
	inFence := false
	for _, raw := range lines {
		line := strings.TrimSuffix(raw, "\n")
		line = strings.TrimSuffix(line, "\r")
		out = append(out, renderMarkdownLine(sanitize.Line(line), &inFence))
	}
	return out
}

var (
	mdHeadingRe = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	mdULRe      = regexp.MustCompile(`^(\s*)([-*+])\s+(.*)$`)
	mdOLRe      = regexp.MustCompile(`^(\s*)(\d+[.)])\s+(.*)$`)
	mdQuoteRe   = regexp.MustCompile(`^(\s*>\s?)(.*)$`)
	mdFenceRe   = regexp.MustCompile("^\\s*(```|~~~)")
	mdRuleRe    = regexp.MustCompile(`^\s*[-*_]{3,}\s*$`)

	mdCodeRe   = regexp.MustCompile("`([^`]*)`")
	mdLinkRe   = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	mdImageRe  = regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)`)
	mdBoldRe   = regexp.MustCompile(`\*\*([^*]+)\*\*|__([^_]+)__`)
	mdItalicRe = regexp.MustCompile(`\*([^*]+)\*|_([^_]+)_`)
)

const (
	mdAccent = "\x1b[1;38;2;137;180;250m"
	mdCode   = "\x1b[38;2;250;179;135m"
	mdLink   = "\x1b[4;38;2;137;220;254m"
	mdDim    = "\x1b[2m"
	mdBold   = "\x1b[1m"
	mdItalic = "\x1b[3m"
	mdReset  = "\x1b[0m"
)

func renderMarkdownLine(line string, inFence *bool) string {
	if mdFenceRe.MatchString(line) {
		*inFence = !*inFence
		return mdDim + line + mdReset
	}
	if *inFence {
		return mdCode + line + mdReset
	}
	if line == "" {
		return ""
	}
	if mdRuleRe.MatchString(line) {
		return mdDim + strings.Repeat("─", maxInt(8, len(line))) + mdReset
	}
	if m := mdHeadingRe.FindStringSubmatch(line); m != nil {
		return mdAccent + strings.Repeat("#", len(m[1])) + " " + renderInline(m[2]) + mdReset
	}
	if m := mdULRe.FindStringSubmatch(line); m != nil {
		return m[1] + mdAccent + "•" + mdReset + " " + renderInline(m[3])
	}
	if m := mdOLRe.FindStringSubmatch(line); m != nil {
		return m[1] + mdAccent + m[2] + mdReset + " " + renderInline(m[3])
	}
	if m := mdQuoteRe.FindStringSubmatch(line); m != nil {
		return m[1] + mdDim + renderInline(m[2]) + mdReset
	}
	return renderInline(line)
}

func renderInline(s string) string {
	if s == "" {
		return s
	}
	var stash []string
	keep := func(styled string) string {
		stash = append(stash, styled)
		return fmt.Sprintf("\x00%d\x00", len(stash)-1)
	}

	s = mdImageRe.ReplaceAllStringFunc(s, func(m string) string {
		parts := mdImageRe.FindStringSubmatch(m)
		return keep(mdDim + "🖼 " + parts[1] + mdReset)
	})
	s = mdCodeRe.ReplaceAllStringFunc(s, func(m string) string {
		return keep(mdCode + m[1:len(m)-1] + mdReset)
	})
	s = mdLinkRe.ReplaceAllStringFunc(s, func(m string) string {
		parts := mdLinkRe.FindStringSubmatch(m)
		return keep(mdLink + parts[1] + mdReset + mdDim + " (" + parts[2] + ")" + mdReset)
	})
	s = mdBoldRe.ReplaceAllStringFunc(s, func(m string) string {
		parts := mdBoldRe.FindStringSubmatch(m)
		text := parts[1]
		if text == "" {
			text = parts[2]
		}
		return keep(mdBold + text + mdReset)
	})
	s = mdItalicRe.ReplaceAllStringFunc(s, func(m string) string {
		parts := mdItalicRe.FindStringSubmatch(m)
		text := parts[1]
		if text == "" {
			text = parts[2]
		}
		return keep(mdItalic + text + mdReset)
	})

	for i, styled := range stash {
		s = strings.ReplaceAll(s, fmt.Sprintf("\x00%d\x00", i), styled)
	}
	return s
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
