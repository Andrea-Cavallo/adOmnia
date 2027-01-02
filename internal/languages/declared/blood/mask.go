package blood

import (
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// source is a Blood text with its strings and comments set apart. It never fails: a broken or half-written
// file keeps as much code as possible.
type source struct {
	text string
	// code is text with every comment blanked and every string byte turned into a quote. Offsets and line
	// breaks are those of text, so a name found in code is at the same place in text.
	code     []byte
	literals []literal
	pairs    []int32 // see bracketPairs
}

// literal is a string (or the part of one between two ${…} holes), a character or a comment.
type literal struct {
	start, end int
	comment    bool
	// open: nothing closes it, so the position right after its last byte is still inside.
	open bool
}

const (
	// maxHoleDepth bounds strings nested in the ${…} of other strings; deeper ones are read as plain text.
	maxHoleDepth = 8
	// maxCharacterLength is the longest character literal, '\u{10FFFF}'.
	maxCharacterLength = 12
	blockQuote         = `"""`
)

// bloodDeclarationLine recognises a line that starts a definition. A string with a line break that would run
// into one is a string still being typed.
var bloodDeclarationLine = regexp.MustCompile(`(?m)^(?:(?:(?:pub|priv|linear|shareable|extern) )*(?:fn|struct|enum|trait|service|layer|bundle|const|type) +[\w.#]+\s*[(<{:=]|impl\b.*\{|test +"|namespace +[\w.]+\s*;?\s*$)`)

func readSource(text string) source {
	m := masker{text: text}
	m.scan(0, len(text), 0)
	code := m.code()
	return source{text: text, code: code, literals: m.literals, pairs: bracketPairs(code)}
}

// inLiteral reports whether a cursor at offset is inside a string or a comment. The expression of a ${…} is code.
func (s source) inLiteral(offset int) bool {
	after := sort.Search(len(s.literals), func(i int) bool { return s.literals[i].start >= offset })
	if after == 0 {
		return false
	}
	last := s.literals[after-1]
	return offset < last.end || offset == last.end && last.open
}

// plain is the text between two offsets without comments, with every run of blanks reduced to one space.
func (s source) plain(start, end int) string {
	kept := []byte(s.text[start:end])
	for i := range kept {
		if s.code[start+i] == ' ' {
			kept[i] = ' ' // a comment, or a space already
		}
	}
	return strings.Join(strings.Fields(string(kept)), " ")
}

type masker struct {
	text     string
	literals []literal
	// lineFrom and lineTo cache the last line end: a long line can hold thousands of strings.
	lineFrom, lineTo int
	// declaration caches the next declaration line found from declarationFrom.
	declarationFrom, declaration int
	// unclosedUntil: no string that starts before it closes past its own line.
	unclosedUntil int
	// missing are the closing marks already searched without success up to the end of the text.
	missing map[string]bool
}

func (m *masker) code() []byte {
	code := []byte(m.text)
	for _, item := range m.literals {
		mark := byte('"')
		if item.comment {
			mark = ' '
		}
		for i := item.start; i < item.end; i++ {
			if code[i] != '\n' && code[i] != '\r' {
				code[i] = mark
			}
		}
	}
	return code
}

func (m *masker) add(start, end int, open bool) {
	m.literals = append(m.literals, literal{start: start, end: end, open: open})
}

// scan records the literals of the code between at and limit. Inside a hole (depth > 0) it stops at the
// closing brace and returns its offset, or -1 when there is none.
func (m *masker) scan(at, limit, depth int) int {
	braces := 0
	for at < limit {
		c := m.text[at]
		switch {
		case isWord(c):
			at = m.word(at, limit, depth)
		case c == '"' || c == '\'':
			at = m.quoted(at, limit, depth)
		case depth == 0 && m.startsComment(at):
			end := min(limit, m.lineEnd(at))
			m.literals = append(m.literals, literal{start: at, end: end, comment: true, open: true})
			at = end
		case depth > 0 && c == '{':
			braces++
			at++
		case depth > 0 && c == '}':
			if braces == 0 {
				return at
			}
			braces--
			at++
		default:
			at++
		}
	}
	return -1
}

// startsComment accepts `//` and a line starting with `#`: a shebang, or the header of a .sig file.
func (m *masker) startsComment(at int) bool {
	if m.text[at] == '#' {
		return at == 0 || m.text[at-1] == '\n'
	}
	return strings.HasPrefix(m.text[at:], "//")
}

// word skips a name; r"…", b"…" and c"…" are strings.
func (m *masker) word(at, limit, depth int) int {
	end := at
	for end < limit && isWord(m.text[end]) {
		end++
	}
	if end >= limit || end-at != 1 {
		return end
	}
	switch prefix := m.text[at]; {
	case prefix == 'r':
		hashes := end
		for hashes < limit && m.text[hashes] == '#' {
			hashes++
		}
		if hashes < limit && m.text[hashes] == '"' {
			return m.verbatim(at, hashes+1, limit, `"`+m.text[end:hashes])
		}
	case (prefix == 'b' || prefix == 'c') && m.text[end] == '"':
		return m.string(stringStart{at, end + 1, false}, limit, depth)
	}
	return end
}

func (m *masker) quoted(at, limit, depth int) int {
	if m.text[at] == '\'' {
		return m.character(at, limit)
	}
	body := at + len(blockQuote)
	if strings.HasPrefix(m.text[at:limit], blockQuote) && strings.TrimSpace(m.text[body:m.lineEnd(body)]) == "" {
		return m.block(at, body, limit, depth)
	}
	return m.string(stringStart{at, at + 1, true}, limit, depth)
}

func (m *masker) character(at, limit int) int {
	end := at + 1
	if end < limit && m.text[end] == '\\' {
		closing := strings.IndexByte(m.text[min(end+2, limit):min(end+maxCharacterLength, limit)], '\'')
		if closing < 0 {
			return end
		}
		end += 2 + closing
	} else if end < limit && m.text[end] != '\n' {
		_, size := utf8.DecodeRuneInString(m.text[end:])
		end += size
	}
	if end >= limit || m.text[end] != '\'' {
		return at + 1 // a lone quote
	}
	m.add(at, end+1, false)
	return end + 1
}

// verbatim is a raw string: no escapes, no holes.
func (m *masker) verbatim(start, body, limit int, closing string) int {
	if !m.missing[closing] {
		if length := strings.Index(m.text[body:limit], closing); length >= 0 {
			end := body + length + len(closing)
			m.add(start, end, false)
			return end
		}
		m.miss(closing, limit)
	}
	end := min(limit, m.lineEnd(body))
	m.add(start, end, true)
	return end
}

func (m *masker) miss(closing string, limit int) {
	if limit < len(m.text) {
		return
	}
	if m.missing == nil {
		m.missing = map[string]bool{}
	}
	m.missing[closing] = true
}

// block is a """ string: it ends at a line that starts with """.
func (m *masker) block(start, body, limit, depth int) int {
	line := m.lineEnd(body)
	for next := line; next < limit && !m.missing[blockQuote]; next = m.lineEnd(next + 1) {
		first := next + 1
		for first < limit && (m.text[first] == ' ' || m.text[first] == '\t') {
			first++
		}
		if first < limit && strings.HasPrefix(m.text[first:limit], blockQuote) {
			m.contents(stringStart{start, body, true}, first, depth, false)
			m.add(first, first+len(blockQuote), false)
			return first + len(blockQuote)
		}
	}
	m.miss(blockQuote, limit)
	line = min(limit, line)
	m.add(start, line, true)
	return line
}

// stringStart is where a string literal and its contents begin.
type stringStart struct {
	start, body int
	holes       bool
}

// string is an ordinary string. It may hold line breaks, so a quote missing on this line is searched below,
// but never past the next declaration: there the string is taken as unfinished and ends with its line.
func (m *masker) string(s stringStart, limit, depth int) int {
	saved := len(m.literals)
	line := min(limit, m.lineEnd(s.body))
	if end, closed := m.contents(s, line, depth, true); closed {
		return end
	}
	if line < limit && s.start >= m.unclosedUntil {
		m.literals = m.literals[:saved]
		wide := min(limit, m.nextDeclaration(line))
		if end, closed := m.contents(s, wide, depth, true); closed {
			return end
		}
		m.unclosedUntil = wide
		m.literals = m.literals[:saved]
		m.contents(s, line, depth, true)
	}
	return line
}

// contents records the text pieces and the holes of a string up to limit, or to its closing quote when quoted.
func (m *masker) contents(s stringStart, limit, depth int, quoted bool) (end int, closed bool) {
	piece := s.start
	for at := s.body; at < limit; {
		switch c := m.text[at]; {
		case c == '"' && quoted:
			m.add(piece, at+1, false)
			return at + 1, true
		case c == '\\' || s.holes && strings.HasPrefix(m.text[at:], "$$"):
			at += 2
		case s.holes && depth < maxHoleDepth && strings.HasPrefix(m.text[at:limit], "${"):
			m.add(piece, at+2, false)
			hole := m.scan(at+2, limit, depth+1)
			if hole < 0 {
				return limit, false
			}
			piece, at = hole, hole+1
		default:
			at++
		}
	}
	m.add(piece, limit, true)
	return limit, false
}

func (m *masker) lineEnd(at int) int {
	if at >= len(m.text) {
		return len(m.text)
	}
	if at < m.lineFrom || at > m.lineTo || m.lineTo == 0 {
		m.lineFrom, m.lineTo = at, len(m.text)
		if length := strings.IndexByte(m.text[at:], '\n'); length >= 0 {
			m.lineTo = at + length
		}
	}
	return m.lineTo
}

func (m *masker) nextDeclaration(at int) int {
	if m.declaration > at && m.declarationFrom <= at {
		return m.declaration
	}
	m.declarationFrom, m.declaration = at, len(m.text)
	if found := bloodDeclarationLine.FindStringIndex(m.text[at:]); found != nil {
		m.declaration = at + found[0]
	}
	return m.declaration
}

func isWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
