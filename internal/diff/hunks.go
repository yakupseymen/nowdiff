package diff

import "fmt"

// LineHunk marks a hunk header inside a condensed diff. The Text field holds
// the standard @@ header.
const LineHunk byte = '@'

// LineGap marks omitted unchanged lines between two hunks. The Text field
// holds a human-readable count such as "⋯ 42 unchanged lines".
const LineGap byte = '~'

// Hunks keeps only changed lines plus the given amount of surrounding context.
// Each kept region is prefixed with a standard @@ hunk header and skipped
// regions are replaced with a gap marker. It returns nil when the input has no
// changed lines.
func Hunks(lines []Line, context int) []Line {
	if context < 0 {
		context = 0
	}
	var changed []int
	for i, l := range lines {
		if l.Kind == '+' || l.Kind == '-' {
			changed = append(changed, i)
		}
	}
	if len(changed) == 0 {
		return nil
	}

	type span struct{ start, end int }
	spans := make([]span, 0, 4)
	start := max(0, changed[0]-context)
	end := min(len(lines), changed[0]+context+1)
	for _, idx := range changed[1:] {
		s := max(0, idx-context)
		e := min(len(lines), idx+context+1)
		if s <= end {
			if e > end {
				end = e
			}
			continue
		}
		spans = append(spans, span{start, end})
		start, end = s, e
	}
	spans = append(spans, span{start, end})

	out := make([]Line, 0, len(changed)+len(spans)*3)
	for i, sp := range spans {
		if i > 0 {
			prev := spans[i-1]
			if skipped := sp.start - prev.end; skipped > 0 {
				out = append(out, Line{
					Kind: LineGap,
					Text: fmt.Sprintf("⋯ %d unchanged lines", skipped),
				})
			}
		}
		oldStart, oldCount := spanRange(lines, sp.start, sp.end, true)
		newStart, newCount := spanRange(lines, sp.start, sp.end, false)
		out = append(out, Line{
			Kind: LineHunk,
			Text: fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldStart, oldCount, newStart, newCount),
		})
		out = append(out, lines[sp.start:sp.end]...)
	}
	return out
}

func spanRange(lines []Line, start, end int, old bool) (int, int) {
	first, count := 0, 0
	for i := start; i < end; i++ {
		n := lines[i].NewNo
		if old {
			n = lines[i].OldNo
		}
		if n <= 0 {
			continue
		}
		if first == 0 {
			first = n
		}
		count++
	}
	if first == 0 {
		// Pure insertion/deletion: anchor at the closest line number before
		// the span so the header stays conventional.
		for i := start - 1; i >= 0; i-- {
			n := lines[i].NewNo
			if old {
				n = lines[i].OldNo
			}
			if n > 0 {
				first = n + 1
				break
			}
		}
	}
	return first, count
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
