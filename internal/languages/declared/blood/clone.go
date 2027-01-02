package blood

import "strings"

// maxCloneTypes bounds the types visited to answer whether one value can be cloned.
const maxCloneTypes = 500

// clonedByParts are the owners of std that can be cloned when what they hold can (std/copy.blood). Their own
// parts are private, or not shown in std.sig.
var clonedByParts = map[string]bool{"std.Vec": true, "std.Map": true, "std.Set": true, "std.Option": true, "std.Result": true}

// cloneable follows the rule of std.Clone in std/copy.blood: a type is judged by its parts, and a linear type, an
// @interior_mut type, a mut reference, a closure and a type parameter cannot be cloned. What is not known whole
// counts as not cloneable. seen holds the types being visited: one that contains itself adds nothing.
func (l *lookup) cloneable(value typeRef, seen map[string]bool) bool {
	text := strings.TrimPrefix(value.text, "view ")
	if strings.HasPrefix(text, "[") && strings.HasSuffix(text, "]") {
		element, _, _ := strings.Cut(text[1:len(text)-1], ";")
		return l.cloneable(typeRef{strings.TrimSpace(element), value.scope}, seen)
	}
	base := baseType(text)
	if base == "" || strings.HasPrefix(text, "mut ") || strings.HasPrefix(text, "move ") {
		return false
	}
	if base == "str" || bloodScalars[base] {
		return true
	}
	item := l.typeNamed(base, value.scope)
	if clonedByParts[bloodPrelude[base]] && item == nil || item != nil && clonedByParts[item.Name] { // known also without std.sig
		arguments := readSource(text[len(base):]).pieces()
		return len(arguments) > 0 && l.allCloneable(arguments, value.scope, seen)
	}
	return item != nil && l.partsCloneable(item, seen)
}

// partsCloneable judges a struct by its fields and an enum by what its variants hold.
func (l *lookup) partsCloneable(item *definition, seen map[string]bool) bool {
	if seen[item.Name] {
		return true
	}
	if item.NoClone || item.Kind != "struct" && item.Kind != "enum" || len(seen) >= maxCloneTypes {
		return false
	}
	seen[item.Name] = true
	for _, part := range item.Members {
		types := []string{part.Type}
		if item.Kind == "enum" {
			types = readSource(part.Signature[len(part.Name):]).pieces()
		}
		if !l.allCloneable(types, scopeOf(item), seen) {
			return false
		}
	}
	return true
}

func (l *lookup) allCloneable(types, scope []string, seen map[string]bool) bool {
	for _, text := range types {
		if !l.cloneable(typeRef{text, scope}, seen) {
			return false
		}
	}
	return true
}

// typeNamed finds a type as it is written: in the namespace, by its full name, or in the prelude.
func (l *lookup) typeNamed(name string, scopes []string) *definition {
	for _, scope := range scopes {
		if item := l.definition(scope + "." + name); item != nil {
			return item
		}
	}
	if item := l.definition(name); item != nil {
		return item
	}
	return l.definition(bloodPrelude[name])
}

// pieces splits the types of `<K, V>`, `(A, B)` and `{ a: A, b: B }`; nothing for a text without a group.
func (s source) pieces() []string {
	c := s.cursor(0, len(s.code))
	c.space()
	open := c.at
	if strings.IndexByte("<({", c.peek()) < 0 || !c.group() {
		return nil
	}
	found := []string{}
	for c = s.cursor(open+1, c.at-1); c.at < c.end; c.at++ {
		c.space()
		start := c.at
		if c.word(); c.take(':') {
			c.space()
			start = c.at
		} else {
			c.at = start
		}
		if text := s.plain(start, c.until(",=\n")); text != "" {
			found = append(found, text)
		}
		c.until(",\n")
	}
	return found
}
