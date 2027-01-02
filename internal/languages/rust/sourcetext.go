package rust

import (
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	byteOrderMark = "\ufeff"
	testAttribute = "#[cfg(test)]"
)

// sourceText is a source file with the positions that the compiler uses.
type sourceText struct {
	content string
	// lines are the offsets where each line starts.
	lines []int
	// tests are the ranges of the items that exist only in the builds with tests.
	tests []textRange
}

type textRange struct{ start, end int }

func newSourceText(content string) sourceText {
	text := sourceText{content: content, lines: []int{0}, tests: testItems(content)}
	for offset := range len(content) {
		if content[offset] == '\n' {
			text.lines = append(text.lines, offset+1)
		}
	}
	return text
}

// matches is false when a span does not fit the file: its offsets and the lines that the compiler read must agree.
func (t sourceText) matches(span cargoSpan) bool {
	if span.ByteStart > span.ByteEnd || !t.isAt(span.ByteStart, span.LineStart, span.ColumnStart) || !t.isAt(span.ByteEnd, span.LineEnd, span.ColumnEnd) {
		return false
	}
	for index, read := range span.Text {
		if line, exists := t.line(span.LineStart + index); !exists || line != read.Text {
			return false
		}
	}
	return true
}

// isAt says whether a byte offset is at a line and a column, which both start at 1. A column is one character.
func (t sourceText) isAt(offset, line, column int) bool {
	if line < 1 || line > len(t.lines) || offset < t.lines[line-1] || offset > len(t.content) {
		return false
	}
	before := strings.TrimPrefix(t.content[t.lines[line-1]:offset], byteOrderMark)
	return !strings.Contains(before, "\n") && utf8.ValidString(before) && utf8.RuneCountInString(before) == column-1
}

// line returns a line as the compiler reads it: without its ending, and without the mark at the start of the file.
func (t sourceText) line(number int) (string, bool) {
	if number < 1 || number > len(t.lines) {
		return "", false
	}
	text, _, _ := strings.Cut(t.content[t.lines[number-1]:], "\n")
	return strings.TrimPrefix(strings.TrimSuffix(text, "\r"), byteOrderMark), true
}

// with applies edits that do not overlap. The compiler suggests lines that end with \n also in a CRLF file.
func (t sourceText) with(edits []suggestedEdit) string {
	edits = slices.SortedFunc(slices.Values(edits), func(a, b suggestedEdit) int {
		return strings.Compare(a.key(), b.key())
	})
	windows := strings.Contains(t.content, "\r\n")
	var fixed strings.Builder
	done := 0
	for _, edit := range edits {
		replacement := *edit.span.Replacement
		if windows {
			replacement = strings.ReplaceAll(strings.ReplaceAll(replacement, "\r\n", "\n"), "\n", "\r\n")
		}
		fixed.WriteString(t.content[done:edit.span.ByteStart])
		fixed.WriteString(replacement)
		done = edit.span.ByteEnd
	}
	fixed.WriteString(t.content[done:])
	return fixed.String()
}

func (t sourceText) onlyInTests(edit suggestedEdit) bool {
	return slices.ContainsFunc(t.tests, func(item textRange) bool {
		return item.start <= edit.span.ByteStart && edit.span.ByteEnd <= item.end
	})
}

// testItems finds the items under #[cfg(test)]. An item that ends sooner than it should only makes fewer fixes.
func testItems(content string) []textRange {
	var items []textRange
	for offset := 0; offset < len(content); {
		if next := skipText(content, offset); next > offset {
			offset = next
			continue
		}
		if strings.HasPrefix(content[offset:], testAttribute) {
			end := itemEnd(content, offset+len(testAttribute))
			items = append(items, textRange{offset, end})
			offset = end
			continue
		}
		offset++
	}
	return items
}

// itemEnd is after the block of an item, or after the first separator outside brackets.
func itemEnd(content string, offset int) int {
	depth := 0
	for offset < len(content) {
		if next := skipText(content, offset); next > offset {
			offset = next
			continue
		}
		switch content[offset] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
			if depth < 0 {
				return offset // the block around the item ends
			}
			if depth == 0 && content[offset] == '}' {
				return offset + 1
			}
		case ';', ',':
			if depth == 0 {
				return offset + 1
			}
		}
		offset++
	}
	return offset
}

// skipText returns the end of the comment, string or character that starts at offset, or offset itself.
func skipText(content string, offset int) int {
	rest := content[offset:]
	switch {
	case strings.HasPrefix(rest, "//"):
		return offset + until(rest, "\n")
	case strings.HasPrefix(rest, "/*"):
		return offset + blockCommentEnd(rest)
	case rest[0] == '"':
		return offset + quotedEnd(rest, '"')
	case rest[0] == '\'':
		return offset + characterEnd(rest)
	case rest[0] == 'r':
		return offset + rawStringEnd(rest)
	}
	return offset
}

// until is the offset after the first mark, or the end of the text.
func until(text, mark string) int {
	if index := strings.Index(text, mark); index >= 0 {
		return index + len(mark)
	}
	return len(text)
}

func blockCommentEnd(text string) int {
	depth := 0
	for offset := 0; offset < len(text); offset++ {
		switch {
		case strings.HasPrefix(text[offset:], "/*"):
			depth++
			offset++
		case strings.HasPrefix(text[offset:], "*/"):
			depth--
			offset++
			if depth == 0 {
				return offset + 1
			}
		}
	}
	return len(text)
}

func quotedEnd(text string, quote byte) int {
	for offset := 1; offset < len(text); offset++ {
		switch text[offset] {
		case '\\':
			offset++
		case quote:
			return offset + 1
		}
	}
	return len(text)
}

// characterEnd is 0 for a lifetime, such as 'a.
func characterEnd(text string) int {
	if strings.HasPrefix(text, `'\`) {
		return quotedEnd(text, '\'')
	}
	_, size := utf8.DecodeRuneInString(text[1:])
	if end := 1 + size; end < len(text) && text[end] == '\'' {
		return end + 1
	}
	return 0
}

// rawStringEnd is 0 when the r does not start a raw string, such as r#"text"#.
func rawStringEnd(text string) int {
	hashes := len(text[1:]) - len(strings.TrimLeft(text[1:], "#"))
	body := 1 + hashes
	if body >= len(text) || text[body] != '"' {
		return 0
	}
	return body + 1 + until(text[body+1:], `"`+strings.Repeat("#", hashes))
}
