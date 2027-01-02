package lint

import (
	"bytes"
	"unicode/utf16"
	"unicode/utf8"
)

var byteOrderMark = []byte("\ufeff")

// Source turns the positions a tool reports into editor ones. The editor does not count a leading byte
// order mark.
type Source struct{ text []byte }

func NewSource(text []byte) Source { return Source{text} }

// UTF16Column is the editor column of a 1-based column that counts characters. A position outside the text
// stays as it is, or at the end of its line.
func (s Source) UTF16Column(line, column int) int {
	text, ok := s.line(line)
	if !ok {
		return max(1, column)
	}
	units := 0
	for range max(0, column-1) {
		character, size := utf8.DecodeRune(text)
		if size == 0 {
			break
		}
		units += utf16.RuneLen(character)
		text = text[size:]
	}
	return units + 1
}

// PositionAt is the editor position of a byte offset of the file, false when it is outside the text.
func (s Source) PositionAt(offset int) (line, column int, ok bool) {
	if offset < 0 || offset > len(s.text) {
		return 0, 0, false
	}
	before := s.text[:offset]
	start := bytes.LastIndexByte(before, '\n') + 1
	units := 0
	for _, character := range string(bytes.TrimPrefix(before[start:], byteOrderMark)) {
		units += utf16.RuneLen(character)
	}
	return bytes.Count(before, []byte("\n")) + 1, units + 1, true
}

func (s Source) line(number int) ([]byte, bool) {
	if number < 1 {
		return nil, false
	}
	text := bytes.TrimPrefix(s.text, byteOrderMark)
	for range number - 1 {
		_, rest, found := bytes.Cut(text, []byte("\n"))
		if !found {
			return nil, false
		}
		text = rest
	}
	text, _, _ = bytes.Cut(text, []byte("\n"))
	return bytes.TrimSuffix(text, []byte("\r")), true
}
