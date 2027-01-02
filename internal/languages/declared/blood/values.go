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
type scope struct {
	start, arm int
	match      bool // the block of a match
	guarded    bool // the names of the current arm are already there, for its guard
	// guard is the offset of that `if`, and guardNames the names before it.
	guard      int
	guardNames []binding
}

// maxWalkSteps bounds the work of a bindingWalk for each byte: a name declared inside the declaration of another
// is read again from every level. Real code stays far below.
const maxWalkSteps = 8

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
	// inMatch: the next block is the one of a match.
	inMatch bool
	// steps counts the bytes read more than once.
	steps int
}

// bindingsAt lists the parameters and the variables visible at offset in item, innermost last. A name whose
// type is not known is listed too, because it hides an outer one.
func (s source) bindingsAt(item definition, offset int) []binding {
	w := &bindingWalk{source: s, limit: offset}
	if !w.run(item.start) {
		return nil // not real code: nothing is known about its names
	}
	return append(w.names, w.pending...)
}

// declarationsOf counts how many times name is declared between two offsets; false when that is not known.
func (s source) declarationsOf(name string, start, end int) (int, bool) {
	w := &bindingWalk{source: s, limit: end, watched: name}
	complete := w.run(start)
	return w.declared, complete
}

// declare counts the watched name; a pattern that repeats it (`.A(x) | .B(x)`) declares it once.
func (w *bindingWalk) declare(found []binding) []binding {
	if w.watched != "" && slices.ContainsFunc(found, func(item binding) bool { return item.name == w.watched }) {
		w.declared++
	}
	return found
}

// run reads the code up to the limit; false when that takes too many steps.
func (w *bindingWalk) run(start int) bool {
	c := w.source.cursor(start, len(w.source.code))
	for c.at < w.limit {
		if w.steps > maxWalkSteps*len(w.source.code) {
			return false
		}
		if isWord(c.peek()) {
			w.word(c)
			continue
		}
		switch c.peek() {
		case '{':
			w.scopes = append(w.scopes, scope{start: len(w.names), arm: -1, match: w.inMatch})
			w.names, w.pending, w.inMatch = append(w.names, w.pending...), nil, false
		case '}':
			w.close()
		case '\n':
			if len(w.pending) > 0 {
				w.lineBreak(c)
				continue
			}
		case '=':
			if c.at+1 < w.limit && c.code[c.at+1] == '>' {
				w.arm(c.at)
			}
		}
		c.at++
	}
	return true
}

// lineBreak forgets the names that belong to the next block, unless the header goes on: a line that ends or
// starts with an operator, or the brace on its own line.
func (w *bindingWalk) lineBreak(c *cursor) {
	before := bytes.TrimRight(c.code[:c.at], " \t\r")
	c.space()
	if strings.IndexByte("&|(,=!.", before[len(before)-1]) < 0 && (c.at >= w.limit || strings.IndexByte("&|).{", c.peek()) < 0) {
		w.pending = nil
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
			if open := c.at; c.group() {
				w.pending = w.declare(w.source.typedNames(open+1, c.at-1))
			} else {
				c.at = open + 1
			}
		}
	case "match":
		w.inMatch = true
	case "if":
		w.guard(start)
	case "is":
		ahead := *c
		ahead.space()
		ahead.take('.')
		ahead.word()
		if open := ahead.at; ahead.peek() == '(' && ahead.group() {
			w.steps += ahead.at - open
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
	ahead := *c
	if ahead.space(); ahead.peek() == '<' {
		ahead.group()
		ahead.space()
	}
	if ahead.peek() == '(' && !ahead.group() {
		return // the header is still being typed
	}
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
	visible := statement.until("\n;}") < w.limit
	w.steps += statement.at - c.at
	if visible {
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
	names := []binding{}
	if last := len(w.scopes) - 1; last >= 0 && w.scopes[last].guarded && w.source.sameHeader(w.scopes[last].guard, offset) {
		names = w.scopes[last].guardNames // one declaration, read at the guard and here
	}
	w.declare(append(names, w.bindArm(offset)...))
}

// sameHeader reports whether the `if` at guard belongs to the arm whose => is at offset: nothing open before the
// `if` is closed in between, as in `[x for x in rows if x > 0]`.
func (s source) sameHeader(guard, offset int) bool {
	depth := 0
	for _, c := range s.code[guard:offset] {
		switch c {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth--; depth < 0 {
				return false
			}
		}
	}
	return true
}

// bindArm puts in scope the names of the pattern that ends at offset, instead of those of the arm before.
func (w *bindingWalk) bindArm(offset int) []binding {
	start := w.armStart(offset)
	if len(w.scopes) > 0 {
		current := &w.scopes[len(w.scopes)-1]
		if !current.guarded {
			if current.arm >= 0 {
				w.names = w.names[:min(current.arm, len(w.names))]
			}
			current.arm = len(w.names)
		}
		current.guarded = false
	}
	names := w.source.patternNames(start, offset)
	w.names = append(w.names, names...)
	return names
}

// guard binds the names of an arm already at its `if`: they are visible in the guard.
func (w *bindingWalk) guard(offset int) {
	before := bytes.TrimRight(w.source.code[:offset], " \t\r\n")
	if len(before) == 0 || len(w.scopes) == 0 {
		return
	}
	current := &w.scopes[len(w.scopes)-1]
	word := len(before)
	for word > 0 && isWord(before[word-1]) {
		word--
	}
	sameLine := bytes.IndexByte(w.source.code[len(before):offset], '\n') < 0
	patternEnds := word < len(before) || strings.IndexByte(`)]}"`, before[len(before)-1]) >= 0
	if !sameLine && !current.match || !patternEnds || bloodKeywords[string(before[word:])] {
		return // an ordinary if: a statement, or a value after = or =>
	}
	current.guardNames = w.bindArm(len(before))
	current.guarded, current.guard = true, offset
}

// armStart is where the arm whose pattern ends at offset begins: after a brace, a line break or the => before.
func (w *bindingWalk) armStart(offset int) int {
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
	w.steps += offset - start
	return w.source.afterPreviousArm(start, offset)
}

// afterPreviousArm skips the body of the arm before, when both are on one line: `.Some(v) => v, .None =>`.
func (s source) afterPreviousArm(start, end int) int {
	if start == 0 || s.code[start-1] != '>' {
		return start
	}
	c := s.cursor(start, end)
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
	for c := s.cursor(start, end); c.at < c.end; {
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
	c := s.cursor(start, len(s.code))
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
