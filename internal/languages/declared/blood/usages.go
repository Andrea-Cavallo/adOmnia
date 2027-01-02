package blood

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// span is a piece of a text, as byte offsets.
type span struct{ start, end int }

// usageTarget is what Find Usages is asked about: a definition, or the uses of a local variable.
type usageTarget struct {
	name string // fully qualified
	// file declares the name, "" when adOmnia does not know it or has only its signature (std).
	file    string
	private bool
	local   []span
}

// selector names the target for the compiler. A private name can repeat in other files, so it goes with its own:
// `<file>:<name>` in k2_resolve_exact_or_priv, compiler/drive/read/show.blood.
func (t usageTarget) selector(root string) string {
	if !t.private || t.file == "" {
		return t.name
	}
	relative, err := filepath.Rel(root, realPath(t.file))
	if err != nil {
		return t.name
	}
	return filepath.ToSlash(relative) + ":" + t.name
}

var errNoName = errors.New("place the cursor on a name to find its usages")

// cannotTell refuses a guess: the usages of another thing with the same name would be wrong.
func cannotTell(word string) error {
	return fmt.Errorf("adOmnia cannot tell what `%s` belongs to here: place the cursor on its declaration, or on a use with the full name", word)
}

// partOf refuses what the compiler does not track by itself: it reports the uses of whole definitions.
func partOf(owner string) error {
	return fmt.Errorf("Blood reports the usages of `%s` as a whole, not of its fields, variants or operations: place the cursor on its name", owner)
}

// targetAt finds what the name at offset stands for.
func (x *index) targetAt(ctx context.Context, here source, offset int, path string) (usageTarget, error) {
	word, receiver, err := here.nameAt(offset)
	if err != nil {
		return usageTarget{}, err
	}
	name := here.text[word.start:word.end]
	l := x.lookupAt(ctx, here, offset, lsp.CompletionRequest{Path: path, Text: here.text})
	if err := ctx.Err(); err != nil {
		return usageTarget{}, err
	}
	if item, ok := here.itemAt(offset); ok {
		if here.nameSpan(item) == word && item.Kind != "impl" {
			return l.target(item.Name), nil
		}
		if here.declaresPart(item, word) {
			return usageTarget{}, partOf(item.Name)
		}
		if receiver == "" {
			if target, found, err := l.localAt(item, word, offset); found || err != nil {
				return target, err
			}
		}
	}
	if receiver == "" {
		if here.isLabel(word) {
			return usageTarget{}, cannotTell(name)
		}
		return l.target(cmp.Or(l.resolve(name, l.scope()), qualifiedName(l.namespace, name))), nil
	}
	return l.memberTarget(receiver, name)
}

// nameAt is the word at offset and the dotted name before it.
func (s source) nameAt(offset int) (word span, receiver string, err error) {
	word = span{offset, offset}
	for word.start > 0 && isWord(s.code[word.start-1]) {
		word.start--
	}
	for word.end < len(s.code) && isWord(s.code[word.end]) {
		word.end++
	}
	name := string(s.code[word.start:word.end])
	before, previous := s.codeBefore(word.start, 1), s.codeBefore(word.start, 2)
	dotted := before == '.' && previous != '.'
	if name == "" || name[0] >= '0' && name[0] <= '9' || before == '@' || s.inLiteral(word.start) || !dotted && before != '#' && (bloodKeywords[name] || bloodScalars[name]) {
		return word, "", errNoName
	}
	if dotted {
		if receiver = receiverBefore(s.code, word.start-1); receiver == "" {
			return word, "", cannotTell(name) // a call, an index, or a variant without its type
		}
	}
	return word, receiver, nil
}

func (s source) codeBefore(offset, distance int) byte {
	if offset < distance {
		return 0
	}
	return s.code[offset-distance]
}

// itemAt is the top-level definition around offset.
func (s source) itemAt(offset int) (definition, bool) {
	line := strings.Count(s.text[:offset], "\n")
	for _, item := range s.definitions() {
		if item.Line <= line && line <= item.EndLine && item.start <= offset {
			return item, true // the operations of a trait come after it
		}
	}
	return definition{}, false
}

// nameSpan is the name in the header of a definition: its last part, or the header itself when it has no name.
func (s source) nameSpan(item definition) span {
	header, ok := s.headerAt(item.start)
	if !ok {
		return span{item.start, item.start}
	}
	if item.Kind == "test" || item.Kind == "prop" || item.Kind == "impl" {
		return span{header.keyword, header.keyword + len(item.Kind)}
	}
	return span{header.after - len(lastPart(header.name)), header.after}
}

// declaresPart reports whether word declares a field, a variant or an operation of item.
func (s source) declaresPart(item definition, word span) bool {
	isFunction := wordBefore(s.code, word.start) == "fn"
	switch item.Kind {
	case "trait", "service", "layer", "impl":
		return isFunction
	case "struct":
		return s.isLabel(word)
	case "enum":
		name := s.text[word.start:word.end]
		before := bytes.TrimRight(s.code[:word.start], " \t\r\n")
		return slices.ContainsFunc(item.Members, func(variant member) bool { return variant.Name == name }) &&
			len(before) > 0 && before[len(before)-1] != '(' && before[len(before)-1] != ':' || s.isLabel(word)
	}
	return false
}

// isLabel reports whether the word is written before a colon: `qty: 1`.
func (s source) isLabel(word span) bool {
	c := &cursor{code: s.code, at: word.end, end: len(s.code)}
	c.inlineSpace()
	return c.peek() == ':'
}

// target is a definition by its full name. An unknown one is left to the compiler, which explains it.
func (l *lookup) target(name string) usageTarget {
	found := usageTarget{name: name}
	for _, file := range l.files {
		if !isBloodSource(file.path) {
			continue // the lines of std.sig are not those of a source
		}
		for _, item := range file.definitions {
			if item.Name == name && item.Kind != "namespace" {
				return usageTarget{name: name, file: file.path, private: item.Private}
			}
		}
	}
	return found
}

// memberTarget resolves `receiver.name`: a companion of a value or of a type, or a name of a namespace.
func (l *lookup) memberTarget(receiver, name string) (usageTarget, error) {
	first, rest, _ := strings.Cut(receiver, ".")
	value, isValue := l.valueOf(first)
	if !isValue && bloodKeywords[first] {
		return usageTarget{}, cannotTell(name) // self.name
	}
	owners := []string{l.resolve(receiver, l.scope())}
	if isValue {
		value = l.field(value, rest)
		base := baseType(value.text)
		if owners = builtinOwners(base); owners == nil {
			owners = []string{l.resolve(base, value.scope)}
		}
	}
	for _, owner := range owners {
		item := l.definition(owner)
		if item != nil && slices.ContainsFunc(item.Members, func(part member) bool { return part.Name == name }) {
			return usageTarget{}, partOf(owner)
		}
		if item != nil && (item.Kind == "trait" || item.Kind == "service") && l.definition(owner+"."+name) != nil {
			return usageTarget{}, partOf(owner)
		}
		if owner != "" && l.definition(owner+"."+name) != nil {
			return l.target(owner + "." + name), nil
		}
	}
	if isValue {
		return usageTarget{}, cannotTell(name)
	}
	return usageTarget{name: cmp.Or(owners[0], receiver) + "." + name}, nil
}

// valueOf is the type of a variable or of a constant; ok is false when name is neither.
func (l *lookup) valueOf(name string) (typed typeRef, ok bool) {
	for _, item := range slices.Backward(l.bindings) {
		if item.name == name {
			return l.typeOfBinding(item), true
		}
	}
	if item := l.definition(l.resolve(name, l.scope())); item != nil && item.Kind == "const" {
		return typeRef{item.Type, scopeOf(item)}, true
	}
	return typeRef{}, false
}

// localAt answers for a variable or a parameter from the text of its function, when only one declaration there
// can be meant.
func (l *lookup) localAt(item definition, word span, offset int) (target usageTarget, found bool, err error) {
	name := l.here.text[word.start:word.end]
	body := l.here.functionAround(item, offset)
	declared := l.here.declarationsOf(name, body.start, body.end)
	if declared == 0 || l.here.isLabel(word) && !l.here.declaresLocal(body, word) {
		return usageTarget{}, false, nil
	}
	if declared > 1 {
		return usageTarget{}, false, fmt.Errorf("adOmnia cannot tell the usages of `%s` apart: this function declares it more than once", name)
	}
	if l.definition(l.resolve(name, l.scope())) != nil {
		return usageTarget{}, false, fmt.Errorf("adOmnia cannot tell the usages of `%s` apart: it is also the name of a definition", name)
	}
	uses := []span{}
	for _, use := range l.here.words(name, body) {
		member := l.here.codeBefore(use.start, 1) == '.' && l.here.codeBefore(use.start, 2) != '.'
		if !member && l.here.mayRedeclare(use) {
			return usageTarget{}, false, fmt.Errorf("adOmnia cannot tell the usages of `%s` apart: a pattern in this function may declare it again", name)
		}
		if !member && (!l.here.isLabel(use) || l.here.declaresLocal(body, use)) {
			uses = append(uses, use)
		}
	}
	return usageTarget{name: name, local: uses}, true, nil
}

var (
	// variantFields is what precedes a name in `x is .Card { a, tip }`. A short body looks the same.
	variantFields = regexp.MustCompile(`\bis\b[^{}]*\{[\w\s,:]*$`)
	// pipeParameters is what precedes a name in the old closures `|a, tip| …`.
	pipeParameters = regexp.MustCompile(`(?:^|[^|])\|[\w\s,:]*$`)
)

// mayRedeclare recognises the declarations that bindingWalk does not read.
func (s source) mayRedeclare(word span) bool {
	before := s.code[bytes.LastIndexByte(s.code[:word.start], '\n')+1 : word.start]
	c := &cursor{code: s.code, at: word.end, end: len(s.code)}
	c.inlineSpace()
	next := c.peek()
	return variantFields.Match(before) || (next == '|' && !bytes.HasPrefix(s.code[c.at:], []byte("||")) || next == ',' || next == ':') && pipeParameters.Match(before)
}

// functionAround is the function around offset: item itself, or one of the operations in its body. A test, and
// anything else with code, is taken whole.
func (s source) functionAround(item definition, offset int) span {
	end := len(s.code)
	for _, next := range s.headers() {
		if next.start > item.start {
			end = next.start
			break
		}
	}
	for c := (&cursor{code: s.code, at: item.start, end: end}); c.at < end; {
		start := c.at
		if c.word() != "fn" {
			if c.at == start {
				c.at++
			}
			continue
		}
		if c.inlineSpace(); c.word() == "" {
			continue // the type fn(A) -> B
		}
		var signature definition
		s.function(&signature, c)
		if c.space(); c.peek() == '{' {
			c.group()
		}
		if start <= offset && offset <= c.at {
			return span{start, c.at}
		}
	}
	return span{item.start, end}
}

// declaresLocal reports whether the word before a colon is a variable with its type, not a field or a named
// argument: after let or for, or in the parentheses of a function, of a loop or of a closure.
func (s source) declaresLocal(body, word span) bool {
	switch wordBefore(s.code, word.start) {
	case "let", "for", "mut", "move", "view":
		return true
	}
	depth, open := 0, word.start-1
	for ; open >= body.start; open-- {
		if c := s.code[open]; c == ')' || c == '}' || c == ']' {
			depth++
		} else if c == '(' || c == '{' || c == '[' {
			if depth == 0 {
				break
			}
			depth--
		}
	}
	if open < body.start || s.code[open] != '(' {
		return false
	}
	before := bytes.TrimRight(s.code[body.start:open], " \t\r\n")
	return bytes.HasSuffix(before, []byte("loop")) || bytes.HasSuffix(before, []byte("{")) || !bytes.ContainsAny(before, "({")
}

// words lists where name is written between two offsets, in the code and as $name in the strings.
func (s source) words(name string, in span) []span {
	found := []span{}
	for at := in.start; ; {
		next := bytes.Index(s.code[at:in.end], []byte(name))
		if next < 0 {
			break
		}
		word := span{at + next, at + next + len(name)}
		at = word.end
		if !isWord(s.codeBefore(word.start, 1)) && (word.end == len(s.code) || !isWord(s.code[word.end])) {
			found = append(found, word)
		}
	}
	for _, item := range s.literals {
		if item.comment || item.start < in.start || item.end > in.end || strings.IndexByte("rbc'", s.text[item.start]) >= 0 {
			continue // raw and byte strings have no holes
		}
		for at := item.start; at < item.end; {
			if s.text[at] != '$' {
				at++
				continue
			}
			c := &cursor{code: []byte(s.text[at+1 : item.end]), end: item.end - at - 1}
			for isWord(c.peek()) {
				c.at++
			}
			if string(c.code[:c.at]) == name {
				found = append(found, span{at + 1, at + 1 + c.at})
			}
			at += max(2, 1+c.at) // $$ is a dollar
		}
	}
	return found
}

// usesIn lists where a definition uses target. A name with another owner is left out when the text says so.
func (s source) usesIn(item definition, target string) []span {
	name := lastPart(target)
	owner := strings.TrimSuffix(strings.TrimSuffix(target, name), ".")
	last := lastPart(owner)
	companion := last != "" && last[0] >= 'A' && last[0] <= 'Z'
	body := span{item.start, item.start + len(s.itemText(item))}
	return slices.DeleteFunc(s.words(name, body), func(use span) bool {
		if s.codeBefore(use.start, 1) == '.' && s.codeBefore(use.start, 2) != '.' {
			receiver := receiverBefore(s.code, use.start-1)
			if receiver == owner || receiver != "" && strings.HasSuffix(owner, "."+receiver) {
				return false
			}
			first := lastPart(receiver)
			return !companion || first != "" && first != "Self" && first[0] >= 'A' && first[0] <= 'Z' // Cart.total is not Line.total
		}
		if companion || owner != item.Namespace && bloodPrelude[name] != target || s.isLabel(use) {
			return true
		}
		return slices.ContainsFunc(s.bindingsAt(item, use.start), func(local binding) bool { return local.name == name })
	})
}

// itemText is the text of a definition, attributes included.
func (s source) itemText(item definition) string {
	end := item.start
	for range item.EndLine - item.Line + 1 {
		next := strings.IndexByte(s.text[end:], '\n')
		if next < 0 {
			return s.text[item.start:]
		}
		end += next + 1
	}
	return s.text[item.start:end]
}
