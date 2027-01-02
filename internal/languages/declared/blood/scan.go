package blood

import (
	"bytes"
	"strings"
)

// definition is one item of a Blood file: a function, a type, an operation of a trait or a service, a test…
// The forms are those of skills/blood/references/language.md and compiler/syntax/parse/item.blood.
type definition struct {
	// Kind is the keyword: fn, struct, enum, const, type, trait, service, layer, bundle, impl, test, prop
	// or namespace.
	Kind string
	// Name is fully qualified (shop.cart.Line.total); the title of a test.
	Name      string
	Namespace string
	// Signature is the header on one line, without visibility and body.
	Signature string
	Doc       string
	Private   bool
	// Line and EndLine are the first line, attributes included, and the last one, both zero-based.
	Line, EndLine int
	Parameters    []parameter
	// Type is what a function returns, or the type of a constant.
	Type string
	// NoClone is set when .clone() does not exist for the type, or when not all of the type is known.
	NoClone bool
	// Members are the fields of a struct or the variants of an enum.
	Members []member

	start int // offset of the first line
}

type parameter struct{ Name, Type string }

type member struct {
	Name, Type, Signature, Doc string
	Private                    bool
}

var (
	bloodKinds = wordSet("fn struct enum const type trait service layer bundle impl test prop namespace")
	// bloodModifiers may precede the keyword of a definition; default and copy are older forms.
	bloodModifiers = wordSet("pub priv linear copy shareable extern")
	// bloodClauses follow the parameters and the result of a function.
	bloodClauses = wordSet("needs fails from requires ensures where")
	// bloodBraceClauses take a group of braces that is not the body.
	bloodBraceClauses = wordSet("needs fails from ensures")
)

func wordSet(words string) map[string]bool {
	set := map[string]bool{}
	for word := range strings.FieldsSeq(words) {
		set[word] = true
	}
	return set
}

// definitions lists the items of the file in order. An item starts at the first column, as Blood's formatter
// writes it, and ends before the next one: a missing brace never hides what follows.
func (s source) definitions() []definition {
	headers := s.headers()
	found := make([]definition, 0, len(headers))
	namespace := ""
	line, counted := 0, 0
	for index, header := range headers {
		end := len(s.code)
		if index+1 < len(headers) {
			end = headers[index+1].start
		}
		end = header.start + len(bytes.TrimRight(s.code[header.start:end], " \t\r\n"))
		if header.kind == "namespace" && header.name != "" {
			namespace = header.name
		}
		line += bytes.Count(s.code[counted:header.start], []byte{'\n'})
		counted = header.start
		if header.name == "" {
			continue // `fn` with no name yet: it only ends the item before it
		}
		item := definition{Kind: header.kind, Name: header.name, Namespace: namespace, Private: header.private, Line: line, start: header.start}
		before := s.code[header.start:header.keyword]
		item.NoClone = bytes.Contains(before, []byte("linear")) || bytes.Contains(before, []byte("@interior_mut"))
		item.EndLine = line + bytes.Count(s.code[header.start:end], []byte{'\n'})
		item.Doc = s.doc(header.start, header.keyword)
		if header.kind != "test" && header.kind != "prop" && header.kind != "namespace" && header.kind != "impl" {
			item.Name = qualifiedName(namespace, header.name)
		}
		found = s.describe(found, item, s.cursor(header.after, end), header.keyword)
	}
	return found
}

// qualifiedName is the rule of sig_qual_name in apps/bdev/skill/sig_lex.blood: a name that already starts with
// the namespace, or with its first part, is complete.
func qualifiedName(namespace, name string) string {
	root, _, _ := strings.Cut(namespace, ".")
	if namespace == "" || strings.HasPrefix(name, root+".") {
		return name
	}
	return namespace + "." + name
}

// header is the start of an item: offsets of its first line, of its keyword and of what follows the name.
type header struct {
	kind, name            string
	private               bool
	start, keyword, after int
}

func (s source) headers() []header {
	found := []header{}
	for at := 0; at < len(s.code); {
		item, ok := s.headerAt(at)
		if ok {
			found = append(found, item)
			at = item.after
		} else {
			at = max(at, item.keyword) // the attributes and modifiers before it start nothing either
		}
		next := bytes.IndexByte(s.code[at:], '\n')
		if next < 0 {
			break
		}
		at += next + 1
	}
	return found
}

// headerAt reads the header of an item that starts at offset. When there is none, keyword is where that became
// certain.
func (s source) headerAt(at int) (header, bool) {
	if c := s.code[at]; c != '@' && !isWord(c) {
		return header{}, false
	}
	c := s.cursor(at, len(s.code))
	c.attributes()
	item := header{start: at}
	for {
		item.keyword = c.at
		word := c.word()
		if bloodKinds[word] {
			item.kind = word
			break
		}
		if !bloodModifiers[word] {
			return item, false
		}
		item.private = item.private || word == "priv"
		c.space()
	}
	c.inlineSpace()
	item.name = s.headerName(item.kind, c)
	item.after = c.at
	return item, true
}

func (s source) headerName(kind string, c *cursor) string {
	switch kind {
	case "test", "prop":
		start := c.at
		for c.at < c.end && c.code[c.at] == '"' {
			c.at++
		}
		return strings.Clone(strings.Trim(s.text[start:c.at], `"`)) // a clone: an index must not keep the whole file
	case "impl":
		start := c.at
		return s.plain(start, c.until("{\n"))
	}
	name := c.word()
	if c.peek() == '.' {
		return "" // `fn Line.` is still being typed
	}
	return name
}

// doc joins the /// lines above an item or a member, also those between its attributes.
func (s source) doc(start, keyword int) string {
	lines := []string{}
	top := strings.LastIndexByte(s.text[:start], '\n') + 1
	for top > 0 {
		previous := strings.LastIndexByte(s.text[:top-1], '\n') + 1
		if !strings.HasPrefix(strings.TrimSpace(s.text[previous:top]), "///") {
			break
		}
		top = previous
	}
	for line := range strings.Lines(s.text[top:keyword]) {
		if text, ok := strings.CutPrefix(strings.TrimSpace(line), "///"); ok {
			lines = append(lines, strings.TrimPrefix(text, " "))
		}
	}
	return strings.Clone(strings.Join(lines, "\n"))
}

// describe reads the rest of the item and appends it, followed by the operations of a trait or a service.
func (s source) describe(found []definition, item definition, c *cursor, keyword int) []definition {
	switch item.Kind {
	case "fn":
		s.function(&item, c)
	case "const":
		if c.space(); c.take(':') {
			c.space()
			start := c.at
			item.Type = s.plain(start, c.until("=;\n"))
		}
	case "type":
		c.until(";\n")
	case "struct", "enum", "trait", "service":
		c.until("{;")
	case "layer":
		if c.until(":{;="); c.take(':') {
			c.result()
			c.clauses()
		}
	case "bundle":
		c.until(";\n")
	}
	item.Signature = s.plain(keyword, max(keyword, c.at))
	index := len(found)
	found = append(found, item)
	if !c.take('{') {
		return found
	}
	body := s.cursor(c.at, c.end)
	switch item.Kind {
	case "struct", "enum":
		found[index].Members = s.members(body, item.Kind == "enum")
	case "trait", "service":
		found = s.operations(found, item, body)
	}
	return found
}

// function reads the parameters, the result and the clauses; the cursor stops at the body.
func (s source) function(item *definition, c *cursor) {
	c.space()
	if c.peek() == '<' {
		c.group()
		c.space()
	}
	if c.peek() != '(' {
		return
	}
	open := c.at
	if c.group() {
		item.Parameters = s.parameters(open+1, c.at-1)
	} else {
		item.Parameters = s.parameters(open+1, c.end)
	}
	end := c.at
	if c.space(); bytes.HasPrefix(c.code[c.at:c.end], []byte("->")) {
		c.at += len("->")
		c.space()
		start := c.at
		c.result()
		item.Type = s.plain(start, c.at)
		end = c.at
	}
	c.clauses()
	c.at = max(end, c.at)
}

// parameters splits `mut a: T, b: U = 1`; a parameter without a type (a closure's) is kept with none.
func (s source) parameters(start, end int) []parameter {
	found := []parameter{}
	for c := s.cursor(start, end); c.at < c.end; c.at++ {
		c.space()
		c.attributes()
		name := c.word()
		for (name == "mut" || name == "move" || name == "view") && isWord(c.afterSpace()) {
			c.space()
			name = c.word()
		}
		typed := ""
		if c.space(); c.take(':') {
			c.space()
			from := c.at
			typed = s.plain(from, c.until(",="))
		}
		if name != "" {
			found = append(found, parameter{Name: name, Type: typed})
		}
		c.until(",")
	}
	return found
}

// members reads the fields or the variants between the braces; a line it does not understand is skipped.
func (s source) members(c *cursor, enum bool) []member {
	found := []member{}
	for c.space(); c.at < c.end && c.peek() != '}'; c.space() {
		start := c.at
		c.attributes()
		keyword := c.at
		name := c.word()
		private := false
		if (name == "priv" || name == "pub") && isWord(c.afterSpace()) {
			private = name == "priv"
			c.space()
			keyword = c.at
			name = c.word()
		}
		item := member{Name: name, Private: private}
		if s.member(&item, c, enum) {
			item.Signature = s.plain(keyword, c.at)
			item.Doc = s.doc(start, keyword)
			found = append(found, item)
		}
		c.until(",;\n}")
		for c.at < c.end && strings.IndexByte(" \t\r\n,;", c.peek()) >= 0 {
			c.at++
		}
		if c.at == start {
			c.at++ // `..` or a stray character
		}
	}
	return found
}

func (s source) member(item *member, c *cursor, enum bool) bool {
	if item.Name == "" {
		return false
	}
	c.inlineSpace()
	if enum {
		if next := c.peek(); next == '{' || next == '(' {
			c.group()
		}
		return true
	}
	if !c.take(':') {
		return false
	}
	c.inlineSpace()
	start := c.at
	item.Type = s.plain(start, c.until(",=\n}"))
	return item.Type != ""
}

// operations appends the functions declared in the body of a trait or a service, qualified by their owner.
func (s source) operations(found []definition, owner definition, c *cursor) []definition {
	line, counted := owner.Line, owner.start
	for c.space(); c.at < c.end && c.peek() != '}'; c.space() {
		first := c.at
		item := definition{Kind: "fn", Namespace: owner.Namespace, Private: owner.Private, start: first}
		keyword, ok := c.operation(&item)
		if !ok {
			c.skip(first)
			continue
		}
		name := strings.TrimPrefix(c.word(), owner.Name+".")
		line += bytes.Count(s.code[counted:first], []byte{'\n'})
		counted = first
		item.Name, item.Line, item.Doc = owner.Name+"."+name, line, s.doc(first, keyword)
		s.function(&item, c)
		item.Signature = s.plain(keyword, c.at)
		if c.space(); c.peek() == '{' {
			c.group()
		}
		item.EndLine = line + bytes.Count(bytes.TrimRight(s.code[first:c.at], " \t\r\n"), []byte{'\n'})
		if name != "" {
			found = append(found, item)
		}
	}
	return found
}

// cursor reads the masked code of one item.
type cursor struct {
	code    []byte
	at, end int
	pairs   []int32 // see bracketPairs; computed at the first group when missing
}

func (s source) cursor(start, end int) *cursor {
	return &cursor{code: s.code, at: start, end: end, pairs: s.pairs}
}

// bracketPairs gives, for the offset of every (, [, { and <, the offset of what closes it, or 0. One pass over
// the code answers every later question, so code full of unclosed brackets is not searched again from each one.
// A < that no > closes before the bracket around it ends is a comparison.
func bracketPairs(code []byte) []int32 {
	pairs := make([]int32, len(code))
	open := []int32{}
	for at, c := range code {
		switch c {
		case '(', '[', '{', '<':
			open = append(open, int32(at))
			continue
		case ')', ']', '}':
			for len(open) > 0 && code[open[len(open)-1]] == '<' {
				open = open[:len(open)-1]
			}
		case '>':
			if at > 0 && (code[at-1] == '-' || code[at-1] == '=') || len(open) == 0 || code[open[len(open)-1]] != '<' {
				continue // ->, => or a comparison
			}
		default:
			continue
		}
		if last := len(open) - 1; last >= 0 {
			pairs[open[last]] = int32(at)
			open = open[:last]
		}
	}
	return pairs
}

// operation reads what precedes the name of an operation and returns the offset of its fn.
func (c *cursor) operation(item *definition) (keyword int, ok bool) {
	c.attributes()
	keyword = c.at
	word := c.word()
	for word == "priv" || word == "pub" {
		item.Private = item.Private || word == "priv"
		c.space()
		keyword = c.at
		word = c.word()
	}
	c.space()
	return keyword, word == "fn"
}

// skip goes past something that is not understood; from is where it was first seen, so it always advances.
func (c *cursor) skip(from int) {
	switch c.peek() {
	case '(', '[', '{':
		c.group()
	default:
		if c.at == from || !isWord(c.peek()) && c.peek() != '}' && c.at < c.end {
			c.at++
		}
	}
}

// peek is the next byte, 0 at the end.
func (c *cursor) peek() byte {
	if c.at >= c.end {
		return 0
	}
	return c.code[c.at]
}

func (c *cursor) take(want byte) bool {
	if c.peek() != want {
		return false
	}
	c.at++
	return true
}

func (c *cursor) space() {
	for c.at < c.end && strings.IndexByte(" \t\r\n", c.code[c.at]) >= 0 {
		c.at++
	}
}

func (c *cursor) inlineSpace() {
	for c.at < c.end && (c.code[c.at] == ' ' || c.code[c.at] == '\t') {
		c.at++
	}
}

func (c *cursor) afterSpace() byte {
	ahead := *c
	ahead.space()
	return ahead.peek()
}

// word reads a dotted name; an escaped part (r#test) loses its mark, as in std.sig.
func (c *cursor) word() string {
	start := c.at
	for c.at < c.end && (isWord(c.code[c.at]) || c.code[c.at] == '.' && c.at+1 < c.end && isWord(c.code[c.at+1]) ||
		c.code[c.at] == '#' && c.at > start && c.code[c.at-1] == 'r') {
		c.at++
	}
	name := string(c.code[start:c.at])
	if strings.Contains(name, "r#") {
		name = strings.ReplaceAll("."+name, ".r#", ".")[1:]
	}
	return name
}

func (c *cursor) attributes() {
	for c.space(); c.peek() == '@'; c.space() {
		c.at++
		c.word()
		if open := c.at; c.peek() == '(' && !c.group() {
			c.at = open // still being typed: what follows is on the next line
			for c.at < c.end && c.code[c.at] != '\n' {
				c.at++
			}
		}
	}
}

// group skips a balanced (…), […], {…} or <…>. When it is not closed the cursor goes to the end.
func (c *cursor) group() bool {
	if c.pairs == nil {
		c.pairs = bracketPairs(c.code)
	}
	if end := int(c.pairs[c.at]); end > 0 && end < c.end {
		c.at = end + 1
		return true
	}
	c.at = c.end
	return false
}

// until goes to the first of stops outside every group and returns its offset.
func (c *cursor) until(stops string) int {
	for c.at < c.end && strings.IndexByte(stops, c.code[c.at]) < 0 {
		switch c.code[c.at] {
		case '(', '[', '{', '<':
			open := c.at
			if c.code[open] == '<' && !c.typeArguments() || !c.group() {
				c.at = open + 1 // a comparison, or not closed: the rest is read as plain code
			}
		default:
			c.at++
		}
	}
	return c.at
}

// typeArguments reports whether the < under the cursor opens Vec<T>, and is not a comparison or a shift.
func (c *cursor) typeArguments() bool {
	return c.at > 0 && isWord(c.code[c.at-1]) && c.at+1 < c.end && strings.IndexByte("<= ", c.code[c.at+1]) < 0
}

// result goes to the end of the type a function returns: a clause, the body, = or ;
func (c *cursor) result() {
	end := c.at
	for c.at < c.end && strings.IndexByte("{};=@", c.peek()) < 0 {
		before := c.at
		switch word := c.word(); {
		case bloodClauses[word] || c.startsFunction(word):
			c.at = end
			return
		case word != "":
			end = c.at
		case strings.IndexByte("([<", c.peek()) >= 0:
			c.group()
			end = c.at
		case c.at == before:
			if strings.IndexByte(" \t\r\n", c.peek()) < 0 {
				end = c.at + 1
			}
			c.at++
		}
	}
	c.at = end
}

// clauses goes past needs, fails, from, requires, ensures and where, to the body or the end of the header.
func (c *cursor) clauses() {
	last, end := "", c.at
	for c.space(); c.at < c.end; c.space() {
		if word := c.word(); word != "" {
			if last == "" && !bloodClauses[word] || c.startsFunction(word) {
				break
			}
			last, end = word, c.at
			continue
		}
		switch next := c.peek(); {
		case next == '{' && bloodBraceClauses[last], next == '(', next == '[':
			c.group()
			last = ")" // what follows the group is not its content
		case next == '{', next == '}', next == ';', next == '@', next == '=' && !c.comparison(), last == "":
			c.at = end
			return
		default:
			c.at++
		}
		end = c.at
	}
	c.at = end
}

// startsFunction reports whether word, just read, begins the next operation. `fn(A) -> B` is a type.
func (c *cursor) startsFunction(word string) bool {
	return word == "pub" || word == "priv" || word == "fn" && c.peek() != '('
}

// comparison reports whether the = under the cursor belongs to ==, !=, <= or >=, and skips to its last byte.
func (c *cursor) comparison() bool {
	if c.at > 0 && strings.IndexByte("!<>=", c.code[c.at-1]) >= 0 {
		return true
	}
	if c.at+1 < c.end && c.code[c.at+1] == '=' {
		c.at++
		return true
	}
	return false
}
