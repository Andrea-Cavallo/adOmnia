package blood

import (
	"context"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// bloodKeywords are the words the editor grammar colours as keywords, without the scalar types. A test compares
// them with frontend/src/components/code-studio/codeStudioBloodLanguage.ts.
var bloodKeywords = wordSet("fn struct enum trait impl service layer bundle type test prop namespace pub priv mut move view linear shareable extern default dyn " +
	"if else match loop while for in continue return break try catch defer errdefer provide let const requires ensures needs fails where from is assert fail quote true false self Self")

var bloodScalars = wordSet("bool str u8 u16 u32 u64 i8 i16 i32 i64 f16 f32 f64")

// bloodPrelude are the std definitions marked @prelude, which resolve without a path. std.sig leaves attributes
// out, so they are listed here (std/, Blood v0.0.25).
var bloodPrelude = map[string]string{
	"Option": "std.Option", "Result": "std.Result", "Vec": "std.Vec", "Map": "std.Map", "Set": "std.Set", "Box": "std.Box",
	"Ordering": "std.Ordering", "NotFound": "std.NotFound", "Malformed": "std.Malformed", "Gen": "std.Gen", "Unsafe": "std.Unsafe",
	"Show": "std.Show", "Eq": "std.Eq", "Ord": "std.Ord", "Hash": "std.Hash", "Default": "std.Default", "Copy": "std.Copy",
	"Clone": "std.Clone", "Discard": "std.Discard", "Storable": "std.Storable", "Portable": "std.Portable", "Shareable": "std.Shareable",
	"Arena": "std.mem.Arena", "Shared": "std.sync.Shared", "Mutex": "std.sync.Mutex", "Atomic": "std.sync.Atomic",
}

// namingWords are followed by a name the user is inventing.
var namingWords = wordSet("fn struct enum trait type const service layer bundle let for namespace prop")

// complete answers completion for `blood lsp`, which offers none. It reads files and never starts a process.
// What is not certain is left out: a value whose type is not written has no members.
func (x *index) complete(ctx context.Context, request lsp.CompletionRequest) []lsp.CompletionItem {
	if !isBloodSource(request.Path) || len(request.Text) > maxSourceBytes || ctx.Err() != nil {
		return nil
	}
	offset, err := lsp.OffsetForPosition(request.Text, request.Position)
	if err != nil {
		return nil
	}
	here := readSource(request.Text)
	at, ok := here.placeAt(offset)
	if !ok {
		return nil
	}
	l := x.lookupAt(ctx, here, offset, request)
	if at.member {
		l.members(at.receiver)
	} else {
		l.names()
	}
	return l.list.items(at.typed)
}

// place is what is written around the cursor: the start of a word and, for a member, what is before the dot.
type place struct {
	typed, receiver string
	member          bool
}

// placeAt answers false where no name can be suggested: in strings, comments, numbers, attributes, after an
// expression whose type is not known, and where the user is inventing a name.
func (s source) placeAt(offset int) (place, bool) {
	if s.inLiteral(offset) {
		return place{}, false
	}
	start := offset
	for start > 0 && isWord(s.code[start-1]) {
		start--
	}
	at := place{typed: s.text[start:offset]}
	if at.typed != "" && at.typed[0] >= '0' && at.typed[0] <= '9' {
		return place{}, false
	}
	before := byte(0)
	if start > 0 {
		before = s.code[start-1]
	}
	switch {
	case before == '@' || before == '#':
		return place{}, false
	case before == '.' && (start == 1 || s.code[start-2] != '.'): // `0..` is a range
		at.member = true
		at.receiver = receiverBefore(s.code, start-1)
		return at, at.receiver != ""
	}
	return at, !namingWords[wordBefore(s.code, start)]
}

// receiverBefore is the dotted name that ends at the dot, "" for anything else (a call, an index, a literal).
func receiverBefore(code []byte, dot int) string {
	start := dot
	for start > 0 && (isWord(code[start-1]) || code[start-1] == '.' || code[start-1] == '#') {
		start--
	}
	c := &cursor{code: code, at: start, end: dot}
	name := c.word()
	if c.at != dot || name == "" || name[0] == '.' || name[0] >= '0' && name[0] <= '9' || start > 0 && code[start-1] == '@' {
		return ""
	}
	return name
}

func wordBefore(code []byte, at int) string {
	end := at
	for end > 0 && (code[end-1] == ' ' || code[end-1] == '\t') {
		end--
	}
	start := end
	for start > 0 && isWord(code[start-1]) {
		start--
	}
	if end == at {
		return ""
	}
	return string(code[start:end])
}

// lookup resolves names as they are seen from the cursor.
type lookup struct {
	namespace string
	bindings  []binding
	here      source
	files     []indexedFile // the current file first
	byName    map[string]*definition
	list      suggestions
}

func (x *index) lookupAt(ctx context.Context, here source, offset int, request lsp.CompletionRequest) *lookup {
	l := &lookup{here: here}
	items := here.definitions()
	var current definition
	for _, item := range items {
		if item.start >= offset {
			break
		}
		l.namespace = item.Namespace
		current = item
	}
	if current.Kind != "" {
		l.bindings = here.bindingsAt(current, offset)
	}
	l.files = append([]indexedFile{{path: request.Path, origin: fromFile, definitions: items}}, x.namesFor(ctx, request.Path, request.OpenTexts)...)
	return l
}

// each visits the definitions that are names.
func (l *lookup) each(visit func(item *definition, from origin)) {
	for index := range l.files {
		file := &l.files[index]
		for i := range file.definitions {
			switch item := &file.definitions[i]; item.Kind {
			case "namespace", "impl", "test", "prop":
			default:
				visit(item, file.origin)
			}
		}
	}
}

// visible applies the rules of the Visibility section of language.md: a private name is for its own namespace in
// its own package, and with a path (p.helper, Line.total) only for its own file.
func (l *lookup) visible(item *definition, from origin, qualified bool) bool {
	return !item.Private || from == fromFile && item.Namespace == l.namespace ||
		from == fromPackage && item.Namespace == l.namespace && !qualified
}

// names suggests what can start an expression or a type.
func (l *lookup) names() {
	hidden := map[string]bool{}
	for _, item := range slices.Backward(l.bindings) {
		if item.name != "_" && !hidden[item.name] {
			hidden[item.name] = true
			l.list.add(rankLocal, lsp.CompletionItem{Label: item.name, Kind: kindVariable, Detail: item.typed})
		}
	}
	prelude := map[string]string{}
	for short, full := range bloodPrelude {
		prelude[full] = short
	}
	l.each(func(item *definition, from origin) {
		if short := prelude[item.Name]; short != "" {
			l.list.definition(rankOf[from], short, item)
		}
		if short := l.bareName(item, from); short != "" {
			if !hidden[short] && !bloodKeywords[short] {
				l.list.definition(rankOf[from], short, item)
			}
			return
		}
		l.otherNamespace(item, from)
	})
	l.list.module(rankStd, "std", "std")
	for short, full := range bloodPrelude { // known also when std.sig is missing
		l.list.add(rankStd, lsp.CompletionItem{Label: short, Kind: kindClass, Detail: full})
	}
	for word := range bloodKeywords {
		l.list.add(rankKeyword, lsp.CompletionItem{Label: word, Kind: kindKeyword})
	}
	for word := range bloodScalars {
		l.list.add(rankKeyword, lsp.CompletionItem{Label: word, Kind: kindKeyword})
	}
}

// bareName is how a definition of the cursor's own namespace is written there, "" when it needs a path.
func (l *lookup) bareName(item *definition, from origin) string {
	if from > fromPackage || !l.visible(item, from, false) {
		return ""
	}
	name := item.Name
	if l.namespace != "" {
		var ok bool
		if name, ok = strings.CutPrefix(name, l.namespace+"."); !ok {
			return ""
		}
	}
	if strings.Contains(name, ".") {
		return ""
	}
	return name
}

// otherNamespace suggests the first part of a path and, for the public names of the package, all of it.
func (l *lookup) otherNamespace(item *definition, from origin) {
	root, _, dotted := strings.Cut(item.Name, ".")
	if !dotted || !l.visible(item, from, true) {
		return
	}
	l.list.module(rankOf[from], root, root)
	short, ok := strings.CutPrefix(item.Name, item.Namespace+".")
	if from > fromPackage || item.Private || item.Namespace == l.namespace || !ok || strings.Contains(short, ".") {
		return
	}
	l.list.module(rankPackage, item.Namespace, item.Namespace)
	l.list.qualified(rankPackage, short, item)
}

// members suggests what follows the dot after receiver: of a value when its first part is a variable or a
// constant, of a type or a namespace otherwise.
func (l *lookup) members(receiver string) {
	first, rest, _ := strings.Cut(receiver, ".")
	for _, item := range slices.Backward(l.bindings) {
		if item.name == first {
			l.valueMembers(l.field(l.typeOfBinding(item), rest))
			return
		}
	}
	if bloodKeywords[first] {
		return // self, Self, return…
	}
	full := l.resolve(receiver, l.scope())
	if full == "" {
		return
	}
	item := l.definition(full)
	if item != nil && item.Kind == "const" {
		l.valueMembers(typeRef{item.Type, scopeOf(item)})
		return
	}
	if item != nil && item.Kind == "enum" {
		for _, variant := range item.Members {
			l.list.member(rankLocal, kindEnumMember, variant)
		}
	}
	prefix := full + "."
	l.each(func(child *definition, from origin) {
		name, ok := strings.CutPrefix(child.Name, prefix)
		if !ok || !l.visible(child, from, true) {
			return
		}
		name, _, deeper := strings.Cut(name, ".")
		if deeper {
			l.list.module(rankOf[from], name, prefix+name)
			return
		}
		l.list.definition(rankOf[from], name, child)
	})
}

// typeRef is a type as it is written, with the namespaces where its names are looked up.
type typeRef struct {
	text  string
	scope []string
}

func (l *lookup) scope() []string { return []string{l.namespace} }

// scopeOf is the namespace of a definition. std.sig does not say it: it is one of the parts of the name.
func scopeOf(item *definition) []string {
	if item.Namespace != "" {
		return []string{item.Namespace}
	}
	scopes := []string{}
	for name := item.Name; strings.Contains(name, "."); {
		name = name[:strings.LastIndexByte(name, '.')]
		scopes = append(scopes, name)
	}
	return scopes
}

func (l *lookup) typeOfBinding(item binding) typeRef {
	if item.typed != "" {
		return typeRef{item.typed, l.scope()}
	}
	if item.initialiser == 0 {
		return typeRef{}
	}
	typed, call := l.here.initialType(item.initialiser)
	if typed == "" {
		return typeRef{}
	}
	full := l.resolve(typed, l.scope())
	if call == "" {
		if built := l.definition(full); built == nil || built.Kind != "struct" {
			return typeRef{}
		}
		return typeRef{typed, l.scope()}
	}
	constructor := l.definition(full + call[len(typed):])
	if full == "" || constructor == nil || constructor.Kind != "fn" || l.resolve(baseType(constructor.Type), scopeOf(constructor)) != full {
		return typeRef{}
	}
	return typeRef{typed, l.scope()}
}

// field follows a path of struct fields (a.b.c) from a value.
func (l *lookup) field(value typeRef, path string) typeRef {
	for path != "" && value.text != "" {
		var name string
		name, path, _ = strings.Cut(path, ".")
		owner := l.definition(l.resolve(baseType(value.text), value.scope))
		value = typeRef{}
		if owner == nil || owner.Kind != "struct" {
			break
		}
		for _, item := range owner.Members {
			if item.Name == name && l.fieldVisible(owner, item) {
				value = typeRef{item.Type, scopeOf(owner)}
			}
		}
	}
	return value
}

func (l *lookup) fieldVisible(owner *definition, item member) bool {
	return !item.Private || owner.Namespace == l.namespace
}

// valueMembers suggests the fields of a value and the companions that take it as their first parameter.
func (l *lookup) valueMembers(value typeRef) {
	if value.text == "" {
		return
	}
	base := baseType(value.text)
	if (base == "str" || !bloodScalars[base]) && l.cloneable(value, map[string]bool{}) {
		l.list.add(rankStd, lsp.CompletionItem{Label: "clone", Kind: kindMethod, Detail: "built in: a copy of the value", Documentation: documentation("Copies the value and everything it owns.")})
	}
	if owners := builtinOwners(base); owners != nil {
		l.companions(owners, func(parameter string) bool {
			return parameter == base || base[0] == '[' && parameter[0] == '[' && len(parameter) == len("[T]")
		})
		return
	}
	full := l.resolve(base, value.scope)
	owner := l.definition(full)
	if owner == nil {
		return
	}
	if owner.Kind == "struct" {
		for _, item := range owner.Members {
			if l.fieldVisible(owner, item) {
				l.list.member(rankLocal, kindField, item)
			}
		}
	}
	name := lastPart(full)
	l.companions([]string{full}, func(parameter string) bool { return lastPart(parameter) == name })
}

// companions suggests the functions of owners whose first parameter is accepted.
func (l *lookup) companions(owners []string, accepts func(parameter string) bool) {
	l.each(func(item *definition, from origin) {
		owner := strings.LastIndexByte(item.Name, '.')
		if item.Kind != "fn" || owner < 0 || !slices.Contains(owners, item.Name[:owner]) || len(item.Parameters) == 0 || !l.visible(item, from, true) {
			return
		}
		if parameter := baseType(item.Parameters[0].Type); parameter != "" && accepts(parameter) {
			l.list.method(rankOf[from], item.Name[owner+1:], item)
		}
	})
}

// builtinOwners says where std keeps the methods of the types of the language: std.text for str, std.bytes and
// std.slice for slices, std.u64 for u64.
func builtinOwners(base string) []string {
	switch {
	case base == "str":
		return []string{"std.text"}
	case base == "[u8]":
		return []string{"std.bytes", "std.slice"}
	case strings.HasPrefix(base, "["):
		return []string{"std.slice"}
	case bloodScalars[base]:
		return []string{"std." + base}
	}
	return nil
}

// baseType is the name of a type without its arguments: Map for `view Map<str, u64>`. A slice keeps its
// element. A tuple or a closure has no name.
func baseType(text string) string {
	for {
		rest, cut := text, false
		for _, mode := range []string{"view ", "mut ", "move "} {
			if after, ok := strings.CutPrefix(rest, mode); ok {
				rest, cut = after, true
			}
		}
		if !cut {
			break
		}
		text = rest
	}
	if strings.HasPrefix(text, "[") && strings.HasSuffix(text, "]") {
		element, _, _ := strings.Cut(text[1:len(text)-1], ";") // [u8; 4] reads like [u8]
		return "[" + element + "]"
	}
	c := &cursor{code: []byte(text), end: len(text)}
	name := c.word()
	if c.peek() == '<' {
		c.group()
	}
	if c.at != len(text) {
		return ""
	}
	return name
}

func lastPart(name string) string { return name[strings.LastIndexByte(name, '.')+1:] }

// resolve turns a name as it is written into a full one: a name of the namespace, a full name, or one of the
// prelude. It answers "" when nothing matches, or when several namespaces could be meant.
func (l *lookup) resolve(name string, scopes []string) string {
	if name == "" {
		return ""
	}
	found := ""
	for _, scope := range scopes {
		if candidate := scope + "." + name; scope != "" && l.exists(candidate) {
			if found != "" {
				return ""
			}
			found = candidate
		}
	}
	if found != "" {
		return found
	}
	if l.exists(name) {
		return name
	}
	first, rest, dotted := strings.Cut(name, ".")
	full := bloodPrelude[first]
	if full == "" {
		return ""
	}
	if dotted {
		full += "." + rest
	}
	if !l.exists(full) {
		return ""
	}
	return full
}

// exists reports whether name is a definition or the start of one.
func (l *lookup) exists(name string) bool {
	found := false
	l.each(func(item *definition, _ origin) {
		found = found || strings.HasPrefix(item.Name, name) && (len(item.Name) == len(name) || item.Name[len(name)] == '.')
	})
	return found
}

// definition is the one with a full name, the nearest to the cursor when there are more; nil when there is none.
func (l *lookup) definition(name string) *definition {
	if l.byName == nil {
		l.byName = map[string]*definition{}
		l.each(func(item *definition, _ origin) {
			if l.byName[item.Name] == nil {
				l.byName[item.Name] = item
			}
		})
	}
	return l.byName[name]
}
