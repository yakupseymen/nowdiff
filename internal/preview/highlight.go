package preview

import (
	"fmt"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
)

// Highlight tokenizes data for path and returns one ANSI styled string per
// line. It returns nil when colors are disabled or no lexer matches. An empty
// style name selects the default monokai palette.
func Highlight(path string, data []byte, colors bool, styleName string) []string {
	if !colors || len(data) == 0 || bytesContainsNUL(data) {
		return nil
	}
	lexer := lexers.Match(path)
	if lexer == nil {
		return nil
	}
	lexer = chroma.Coalesce(lexer)
	if styleName == "" {
		styleName = "monokai"
	}
	style := styles.Get(styleName)
	if style == nil {
		style = styles.Fallback
	}
	iterator, err := lexer.Tokenise(nil, string(data))
	if err != nil {
		return nil
	}

	var lines []string
	var b strings.Builder
	for token := iterator(); token != chroma.EOF; token = iterator() {
		prefix := sgr(style.Get(token.Type))
		text := token.Value
		text = strings.ReplaceAll(text, "\r\n", "\n")
		text = strings.ReplaceAll(text, "\r", "")
		text = strings.ReplaceAll(text, "\t", "    ")
		text = stripControls(text)
		for {
			idx := strings.IndexByte(text, '\n')
			if idx < 0 {
				if text != "" {
					b.WriteString(prefix)
					b.WriteString(text)
					b.WriteString("\x1b[0m")
				}
				break
			}
			part := text[:idx]
			if part != "" {
				b.WriteString(prefix)
				b.WriteString(part)
				b.WriteString("\x1b[0m")
			}
			lines = append(lines, b.String())
			b.Reset()
			text = text[idx+1:]
		}
	}
	if b.Len() > 0 {
		lines = append(lines, b.String())
	}
	return lines
}

func sgr(entry chroma.StyleEntry) string {
	var codes []string
	if entry.Colour.IsSet() {
		codes = append(codes, fmt.Sprintf("38;2;%d;%d;%d", entry.Colour.Red(), entry.Colour.Green(), entry.Colour.Blue()))
	}
	if entry.Bold == chroma.Yes {
		codes = append(codes, "1")
	}
	if entry.Italic == chroma.Yes {
		codes = append(codes, "3")
	}
	if entry.Underline == chroma.Yes {
		codes = append(codes, "4")
	}
	if len(codes) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(codes, ";") + "m"
}

func stripControls(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			b.WriteRune('·')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func bytesContainsNUL(data []byte) bool {
	for _, b := range data {
		if b == 0 {
			return true
		}
	}
	return false
}
