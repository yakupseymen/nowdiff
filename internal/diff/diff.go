package diff

import (
	"strings"

	"github.com/pmezard/go-difflib/difflib"
)

// SplitLines splits data into lines while keeping line endings. A trailing
// newline does not create an extra empty line.
func SplitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	s := string(data)
	lines := strings.SplitAfter(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func LineCount(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := strings.Count(string(data), "\n")
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

func Opcodes(a, b []byte) []difflib.OpCode {
	al := SplitLines(a)
	bl := SplitLines(b)
	return difflib.NewMatcher(al, bl).GetOpCodes()
}

// Stats returns added and deleted line counts. known is false when the diff
// exceeds the configured limits.
func Stats(a, b []byte, maxLines int, maxBytes int64) (added, deleted int, known bool) {
	if maxBytes > 0 && int64(len(a)+len(b)) > maxBytes {
		return 0, 0, false
	}
	al := SplitLines(a)
	bl := SplitLines(b)
	if maxLines > 0 && len(al)+len(bl) > maxLines {
		return 0, 0, false
	}
	for _, op := range difflib.NewMatcher(al, bl).GetOpCodes() {
		switch op.Tag {
		case 'r':
			deleted += op.I2 - op.I1
			added += op.J2 - op.J1
		case 'd':
			deleted += op.I2 - op.I1
		case 'i':
			added += op.J2 - op.J1
		}
	}
	return added, deleted, true
}

type Line struct {
	Kind  byte // ' ', '+', '-'
	Text  string
	OldNo int
	NewNo int
}

type Row struct {
	Kind  byte // ' ', '+', '-'
	OldNo int
	NewNo int
	Old   string
	New   string
}

// Unified builds a complete unified diff (without hunk headers). The caller is
// responsible for limiting the number of lines.
func Unified(a, b []byte) []Line {
	al := SplitLines(a)
	bl := SplitLines(b)
	var out []Line
	oldNo, newNo := 1, 1
	for _, op := range difflib.NewMatcher(al, bl).GetOpCodes() {
		switch op.Tag {
		case 'e':
			for i := op.I1; i < op.I2; i++ {
				out = append(out, Line{Kind: ' ', Text: al[i], OldNo: oldNo, NewNo: newNo})
				oldNo++
				newNo++
			}
		case 'd':
			for i := op.I1; i < op.I2; i++ {
				out = append(out, Line{Kind: '-', Text: al[i], OldNo: oldNo})
				oldNo++
			}
		case 'i':
			for j := op.J1; j < op.J2; j++ {
				out = append(out, Line{Kind: '+', Text: bl[j], NewNo: newNo})
				newNo++
			}
		case 'r':
			for i := op.I1; i < op.I2; i++ {
				out = append(out, Line{Kind: '-', Text: al[i], OldNo: oldNo})
				oldNo++
			}
			for j := op.J1; j < op.J2; j++ {
				out = append(out, Line{Kind: '+', Text: bl[j], NewNo: newNo})
				newNo++
			}
		}
	}
	return out
}

// SideBySide aligns deletions and insertions in a replace block.
func SideBySide(a, b []byte) []Row {
	al := SplitLines(a)
	bl := SplitLines(b)
	var out []Row
	oldNo, newNo := 1, 1
	for _, op := range difflib.NewMatcher(al, bl).GetOpCodes() {
		switch op.Tag {
		case 'e':
			for i := op.I1; i < op.I2; i++ {
				out = append(out, Row{Kind: ' ', OldNo: oldNo, NewNo: newNo, Old: al[i], New: bl[op.J1+(i-op.I1)]})
				oldNo++
				newNo++
			}
		case 'd':
			for i := op.I1; i < op.I2; i++ {
				out = append(out, Row{Kind: '-', OldNo: oldNo, Old: al[i]})
				oldNo++
			}
		case 'i':
			for j := op.J1; j < op.J2; j++ {
				out = append(out, Row{Kind: '+', NewNo: newNo, New: bl[j]})
				newNo++
			}
		case 'r':
			del := op.I2 - op.I1
			ins := op.J2 - op.J1
			n := del
			if ins > n {
				n = ins
			}
			for k := 0; k < n; k++ {
				var row Row
				if k < del {
					row.Kind = '-'
					row.OldNo = oldNo
					row.Old = al[op.I1+k]
					oldNo++
				}
				if k < ins {
					row.NewNo = newNo
					row.New = bl[op.J1+k]
					newNo++
				}
				if k < del && k < ins {
					row.Kind = '~'
				} else if k < del {
					row.Kind = '-'
				} else {
					row.Kind = '+'
				}
				out = append(out, row)
			}
		}
	}
	return out
}
