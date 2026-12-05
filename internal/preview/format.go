// Package preview turns raw file contents into view-friendly text: pretty
// printed structured data and terminal syntax highlighting.
package preview

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Format pretty-prints structured files and returns the display kind. Unknown
// files are returned unchanged with an empty kind.
func Format(path string, data []byte) ([]byte, string) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		if formatted, ok := formatJSON(data); ok {
			return formatted, "json"
		}
	case ".csv":
		if formatted, ok := formatCSV(data, ','); ok {
			return formatted, "csv"
		}
	case ".tsv":
		if formatted, ok := formatCSV(data, '\t'); ok {
			return formatted, "tsv"
		}
	case ".md", ".markdown", ".mdx":
		return data, "markdown"
	}
	return data, ""
}

func formatJSON(data []byte) ([]byte, bool) {
	if len(bytes.TrimSpace(data)) == 0 {
		return data, false
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, data, "", "  "); err != nil {
		return data, false
	}
	buf.WriteByte('\n')
	return buf.Bytes(), true
}

func formatCSV(data []byte, delim rune) ([]byte, bool) {
	reader := csv.NewReader(bytes.NewReader(data))
	reader.Comma = delim
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil || len(records) == 0 {
		return data, false
	}
	cols := 0
	for _, rec := range records {
		if len(rec) > cols {
			cols = len(rec)
		}
	}
	if cols == 0 {
		return data, false
	}
	widths := make([]int, cols)
	for _, rec := range records {
		for i, field := range rec {
			field = cleanCell(field)
			if w := utf8.RuneCountInString(field); w > widths[i] {
				widths[i] = w
			}
		}
	}
	limit := 40
	for i := range widths {
		if widths[i] > limit {
			widths[i] = limit
		}
	}
	var b strings.Builder
	for _, rec := range records {
		for i := 0; i < cols; i++ {
			field := ""
			if i < len(rec) {
				field = cleanCell(rec[i])
			}
			if i > 0 {
				b.WriteString("  ")
			}
			b.WriteString(padCell(field, widths[i]))
		}
		b.WriteByte('\n')
	}
	return []byte(b.String()), true
}

func cleanCell(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "␤")
	s = strings.ReplaceAll(s, "\t", "    ")
	return s
}

func padCell(s string, width int) string {
	n := utf8.RuneCountInString(s)
	if n > width {
		runes := []rune(s)
		if width <= 1 {
			return string(runes[:width])
		}
		return string(runes[:width-1]) + "…"
	}
	return s + strings.Repeat(" ", width-n)
}
