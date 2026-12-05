// Package sanitize removes terminal control characters from untrusted text
// before it reaches a terminal. File names, paths, branch names, and error
// messages can contain escape sequences on Unix, so every value that does not
// come from nowdiff itself is passed through Text or Line.
package sanitize

import "strings"

const replacement = '·'

// Text sanitizes a value that is rendered on a single line, such as a path,
// branch name, or status message. Newlines, tabs, and all other C0, DEL, and
// C1 control characters are replaced so the value cannot change terminal state.
func Text(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if isControl(r) {
			b.WriteRune(replacement)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Line sanitizes one line of file content. Tabs are expanded to spaces so the
// text keeps its visual shape, while every other control character is
// replaced.
func Line(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString("    ")
		case isControl(r):
			b.WriteRune(replacement)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Multiline sanitizes text that may legitimately contain line breaks, such as
// a rendered message or a warning. Newlines and tabs are kept; every other
// control character is replaced.
func Multiline(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case isControl(r):
			b.WriteRune(replacement)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isControl(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f)
}
