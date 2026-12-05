package snapshot

import (
	"bytes"
	"unicode/utf8"
)

var (
	utf16LE = []byte{0xFF, 0xFE}
	utf16BE = []byte{0xFE, 0xFF}
	utf8BOM = []byte{0xEF, 0xBB, 0xBF}
)

// LooksBinary applies a pragmatic text/binary heuristic to the first bytes of
// a file. UTF-16 files are treated as text; other encodings with many invalid
// UTF-8 sequences are treated as binary.
func LooksBinary(head []byte) bool {
	if len(head) == 0 {
		return false
	}
	if bytes.HasPrefix(head, utf16LE) || bytes.HasPrefix(head, utf16BE) || bytes.HasPrefix(head, utf8BOM) {
		return false
	}
	if bytes.IndexByte(head, 0) >= 0 {
		return true
	}
	// Do not let a truncated multi-byte rune at the end flip the result.
	if len(head) > 4 && !utf8.Valid(head) {
		if utf8.Valid(head[:len(head)-3]) || utf8.Valid(head[:len(head)-2]) || utf8.Valid(head[:len(head)-1]) {
			return false
		}
		return true
	}
	return !utf8.Valid(head)
}

// DecodeText converts UTF-8, UTF-16LE, and UTF-16BE content to UTF-8. Invalid
// bytes are replaced with the Unicode replacement character.
func DecodeText(data []byte) []byte {
	if bytes.HasPrefix(data, utf16LE) {
		return decodeUTF16(data[2:], true)
	}
	if bytes.HasPrefix(data, utf16BE) {
		return decodeUTF16(data[2:], false)
	}
	if bytes.HasPrefix(data, utf8BOM) {
		return data[3:]
	}
	if utf8.Valid(data) {
		return data
	}
	return bytes.ToValidUTF8(data, []byte("\uFFFD"))
}

func decodeUTF16(data []byte, littleEndian bool) []byte {
	out := make([]byte, 0, len(data))
	for i := 0; i+1 < len(data); i += 2 {
		var r rune
		if littleEndian {
			r = rune(uint16(data[i]) | uint16(data[i+1])<<8)
		} else {
			r = rune(uint16(data[i])<<8 | uint16(data[i+1]))
		}
		if r >= 0xD800 && r <= 0xDBFF && i+3 < len(data) {
			var r2 rune
			if littleEndian {
				r2 = rune(uint16(data[i+2]) | uint16(data[i+3])<<8)
			} else {
				r2 = rune(uint16(data[i+2])<<8 | uint16(data[i+3]))
			}
			if r2 >= 0xDC00 && r2 <= 0xDFFF {
				r = ((r - 0xD800) << 10) + (r2 - 0xDC00) + 0x10000
				i += 2
			}
		}
		out = utf8.AppendRune(out, r)
	}
	return out
}
