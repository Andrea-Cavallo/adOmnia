package blood

import (
	"bytes"
	"slices"
	"strings"
)

// binding is a local name visible at the cursor. Its type is known only when it is written: after the name, or
// in an initialiser that builds the value (see initialType).
type binding struct {
	name, typed string
	// initialiser is the offset of what follows `let name =`, 0 when there is none.
	initialiser int
}

// scope holds the names of a pair of braces. arm is where those of the current match arm start.
type scope struct{ start, arm int }

// bindingWalk reads the code from the start of an item to the cursor and keeps the names still in scope.
type bindingWalk struct {
	source source
	limit  int
	names  []binding
	scopes []scope
	// pending belong to the next block: the parameters of a function, the variable of a for.
	pending []binding
	// watched is a name whose declarations are counted, also those out of scope at the end of the walk.
	watched  string
	declared int
}

// bindingsAt lists the parameters and the variables visible at offset in item, innermost last. A name whose
// type is not known is listed too, because it hides an outer one.
func (s source) bindingsAt(item definition, offset int) []binding {
	w := &bindingWalk{source: s, limit: offset}
	w.run(item.start)
	return append(w.names, w.pending...)
}

// declarationsOf counts how many times name is declared between two offsets.
func (s source) declarationsOf(name string, start, end int) int {
	w := &bindingWalk{source: s, limit: end, watched: name}
	w.run(start)
	return w.declared
}

// declare counts the watched name; a pattern that repeats it (`.A(x) | .B(x)`) declares it once.
func (w *bindingWalk) declare(found []binding) []binding {
	if w.watched != "" && slices.ContainsFunc(found, func(item binding) bool { return item.name == w.watched }) {
		w.declared++
	}
	return found
}

func (w *bindingWalk) run(start int) {
	c := &cursor{code: w.source.code, at: start, end: len(w.source.code)}
	for c.at < w.limit {
		if isWord(c.peek()) {
			w.word(c)
			continue
		}
		switch c.peek() {
		case '{':
			w.scopes = append(w.scopes, scope{start: len(w.names), arm: -1})
			w.names, w.pending = append(w.names, w.pending...), nil
		case '}':
			w.close()
		case '\n':
			w.pending = nil
		case '=':
			if c.at+1 < w.limit && c.code[c.at+1] == '>' {
				w.arm(c.at)
			}
		}
		c.at++
	}
}

func (w *bindingWalk) close() {
	if len(w.scopes) == 0 {
		return
	}
	last := len(w.scopes) - 1
	w.names = w.names[:w.scopes[last].start]
	w.scopes = w.scopes[:last]
}

func (w *bindingWalk) word(c *cursor) {
	start := c.at
	word := c.word()
	if start > 0 && c.code[start-1] == '.' {
		return // a member named like a keyword
	}
	switch word {
	case "fn":
		w.function(c)
	case "let":
		w.let(c)
	case "for":
		w.forLoop(c)
	case "loop":
		if c.space(); c.peek() == '(' {
			open := c.at
			c.group()
			w.pending = w.declare(w.source.typedNames(open+1, c.at-1))
		}
	case "is":
		ahead := *c
		ahead.space()
		ahead.take('.')
		ahead.word()
		if open := ahead.at; ahead.peek() == '(' {
			ahead.group()
			w.pending = append(w.pending, w.declare(w.source.patternNames(open, ahead.at))...)
		}
	}
}

// function enters a function, top-level or an operation: nothing outside it is visible.
func (w *bindingWalk) function(c *cursor) {
	if c.peek() == '(' {
		return // the type fn(A) -> B
	}
	c.space()
	c.word()
	var item definition
	w.source.function(&item, c)
	if c.at > w.limit {
		return // the cursor is in the header
	}
	c.space()
	w.pending = nil
	for _, parameter := range item.Parameters {
		w.pending = append(w.pending, binding{name: parameter.Name, typed: parameter.Type})
	}
	w.declare(w.pending)
}

func (w *bindingWalk) let(c *cursor) {
	c.space()
	statement := *c
	first := statement.word()
	statement.space()
	found := []binding{{name: first}}
	switch {
	case first != "" && statement.take(':'):
		statement.space()
		from := statement.at
		found[0].typed = w.source.plain(from, statement.until("=\n;"))
	case first != "" && statement.peek() == '=':
	default:
		from := c.at
		found = w.source.patternNames(from, statement.until("=\n;"))
	}
	w.declare(found)
	if statement.take('=') && len(found) == 1 {
		statement.inlineSpace()
		found[0].initialiser = statement.at
	}
	if statement.until("\n;}") < w.limit {
		w.names = append(w.names, found...) // a name is not visible in its own initialiser
	}
}

func (w *bindingWalk) forLoop(c *cursor) {
	c.space()
	start := c.at
	for c.at < c.end && c.peek() != '\n' && c.peek() != '{' {
		before := c.at
		if c.word() == "in" {
			names := w.source.typedNames(start, before)
			if len(names) == 0 || strings.ContainsAny(string(c.code[start:before]), "(,") {
				names = w.source.patternNames(start, before)
			}
			w.pending = w.declare(names)
			return
		}
		if c.at == before {
			c.at++
		}
	}
}

// arm binds the names of a match arm or the parameters of a closure: what is between the => at offset and the
// start of the arm. Their types are not written, except in `{ (a: Row) => … }`, which is left unknown.
func (w *bindingWalk) arm(offset int) {
	start := offset
	for depth := 0; start > 0; start-- {
		switch c := w.source.code[start-1]; {
		case c == '}' || c == ')':
			depth++
			continue
		case c == '{' || c == '(':
			depth--
		case c == '\n' && depth == 0 || c == '>' && start > 1 && w.source.code[start-2] == '=':
			depth = -1
		}
		if depth < 0 {
			break
		}
	}
	if len(w.scopes) > 0 {
		current := &w.scopes[len(w.scopes)-1]
		if current.arm >= 0 {
			w.names = w.names[:min(current.arm, len(w.names))]
		}
		current.arm = len(w.names)
	}
	w.names = append(w.names, w.declare(w.source.patternNames(w.source.afterPreviousArm(start, offset), offset))...)
}

// afterPreviousArm skips the body of the arm before, when both are on one line: `.Some(v) => v, .None =>`.
func (s source) afterPreviousArm(start, end int) int {
	if start == 0 || s.code[start-1] != '>' {
		return start
	}
	c := &cursor{code: s.code, at: start, end: end}
	if c.space(); c.peek() == '{' {
		c.group()
		c.take(',')
		return c.at
	}
	if c.until(","); c.take(',') {
		return c.at
	}
	return start
}

// patternNames lists the names a pattern binds: its lower-case words. A field name that is only matched is
// listed too, which at worst hides an outer variable.
func (s source) patternNames(start, end int) []binding {
	found := []binding{}
	for c := (&cursor{code: s.code, at: start, end: end}); c.at < c.end; {
		qualified := c.at > 0 && c.code[c.at-1] == '.'
		name := c.word()
		if name == "" {
			c.at++
			continue
		}
		if name == "if" {
			break // the guard declares nothing
		}
		if first := name[0]; !qualified && (first >= 'a' && first <= 'z' || first == '_') && !strings.Contains(name, ".") && !bloodKeywords[name] {
			found = append(found, binding{name: name})
		}
	}
	return found
}

// typedNames reads `i: u64 = 0, acc: Row` as parameters are.
func (s source) typedNames(start, end int) []binding {
	found := []binding{}
	for _, item := range s.parameters(start, max(start, end)) {
		found = append(found, binding{name: item.Name, typed: item.Type})
	}
	return found
}

// initialType is the type an initialiser builds: `T { … }` or `T.make(…)`, alone in its statement. call is the
// companion function used, whose signature must confirm the type.
func (s source) initialType(start int) (typed, call string) {
	c := &cursor{code: s.code, at: start, end: len(s.code)}
	path := c.word()
	if path == "" {
		return "", ""
	}
	if c.peek() == '<' && !c.group() {
		return "", ""
	}
	if c.peek() == '(' {
		if !c.group() {
			return "", ""
		}
		c.take('?')
		if owner := strings.LastIndexByte(path, '.'); owner > 0 && c.endsStatement() {
			return path[:owner], path
		}
		return "", ""
	}
	c.inlineSpace()
	last := path[strings.LastIndexByte(path, '.')+1:]
	if c.peek() != '{' || last[0] < 'A' || last[0] > 'Z' || !c.group() || !c.endsStatement() {
		return "", ""
	}
	return path, ""
}

// endsStatement reports whether nothing else belongs to the expression: a call may go on with .next() on the
// line below.
func (c *cursor) endsStatement() bool {
	c.inlineSpace()
	rest := c.code[c.at:c.end]
	if len(rest) > 0 && strings.IndexByte("\r\n;}", rest[0]) < 0 {
		return false
	}
	rest = bytes.TrimLeft(rest, " \t\r\n")
	return len(rest) == 0 || rest[0] != '.' && rest[0] != '?'
}
