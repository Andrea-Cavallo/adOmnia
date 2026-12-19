package java

import (
	"regexp"
	"strings"
)

// Un mapping può usare costanti (`@GetMapping(Api.SHIPMENTS)`, `BASE + "/{id}"`) dichiarate in un altro
// file. L'estrazione per file non le conosce: il percorso tiene un marcatore `<const:Nome>` che chi ha
// visto tutto il progetto (devcontext) sostituisce con ResolveConstants.
const (
	constMarkerOpen  = "<const:"
	constMarkerClose = ">"
)

var (
	javaIdentifierPath = regexp.MustCompile(`^[A-Za-z_$][\w$]*(?:\.[A-Za-z_$][\w$]*)*$`)
	constMarkerPattern = regexp.MustCompile(`<const:([\w$.]+)>`)
	stringConstantDecl = regexp.MustCompile(`\b(?:static\s+final|final\s+static)\s+String\s+([A-Za-z_$][\w$]*)\s*=\s*([^;]+);`)
	typeDeclPattern    = regexp.MustCompile(`\b(?:class|interface|enum|record)\s+([A-Za-z_$][\w$]*)`)
)

// HasConstantMarker dice se un percorso aspetta ancora la risoluzione delle costanti.
func HasConstantMarker(path string) bool { return strings.Contains(path, constMarkerOpen) }

// splitOutsideQuotes divide sul separatore fuori da stringhe, parentesi e graffe (splitTopLevel non salta le stringhe).
func splitOutsideQuotes(text string, separator byte) []string {
	var parts []string
	depth, start := 0, 0
	var quote byte
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(' || c == '{' || c == '[':
			depth++
		case c == ')' || c == '}' || c == ']':
			depth--
		case c == separator && depth == 0:
			parts = append(parts, text[start:i])
			start = i + 1
		}
	}
	return append(parts, text[start:])
}

// concatExpression traduce `A.B + "/x"` in `<const:A.B>/x`; ok è falso se un pezzo non è né un
// letterale né un nome (chiamate, operatori, testo che non sappiamo valutare).
func concatExpression(expression string) (string, bool) {
	var out strings.Builder
	for _, part := range splitOutsideQuotes(expression, '+') {
		part = strings.TrimSpace(part)
		switch {
		case len(part) >= 2 && part[0] == '"' && part[len(part)-1] == '"':
			out.WriteString(unquote(part[1 : len(part)-1]))
		case javaIdentifierPath.MatchString(part):
			out.WriteString(constMarkerOpen + part + constMarkerClose)
		default:
			return "", false
		}
	}
	return out.String(), true
}

// pathExpression è il percorso di un mapping che usa costanti, con i marcatori; "" se l'argomento del
// percorso è solo letterale (lo legge annotationPath) o non si sa valutare.
func pathExpression(args string) string {
	args = strings.TrimSpace(args)
	args = strings.TrimSuffix(strings.TrimPrefix(args, "("), ")")
	for index, argument := range splitOutsideQuotes(args, ',') {
		argument = strings.TrimSpace(argument)
		if name, value, named := strings.Cut(argument, "="); named && javaIdentifierPath.MatchString(strings.TrimSpace(name)) {
			if key := strings.TrimSpace(name); key != "value" && key != "path" {
				continue
			}
			argument = strings.TrimSpace(value)
		} else if index > 0 {
			continue
		}
		if strings.HasPrefix(argument, "{") {
			argument = strings.TrimSpace(splitOutsideQuotes(strings.TrimSuffix(strings.TrimPrefix(argument, "{"), "}"), ',')[0])
		}
		expression, ok := concatExpression(argument)
		if ok && HasConstantMarker(expression) {
			return expression
		}
		return ""
	}
	return ""
}

// StringConstantsInFile sono le costanti `static final String` del file, con il valore in forma di
// percorso (letterali concatenati, altre costanti come marcatori). Ogni costante è registrata con il
// nome semplice e con quelli qualificati dalle classi che la contengono (`Api.X`, `TrackingConstants.Api.X`).
func StringConstantsInFile(data []byte) map[string]string {
	text := string(data)
	declarations := stringConstantDecl.FindAllStringSubmatchIndex(text, -1)
	if len(declarations) == 0 {
		return nil
	}
	constants := map[string]string{}
	for _, match := range declarations {
		value, ok := concatExpression(text[match[4]:match[5]])
		if !ok {
			continue
		}
		name := text[match[2]:match[3]]
		qualified := name
		enclosing := enclosingTypes(text, match[0])
		for i := len(enclosing); i >= 0; i-- {
			if i < len(enclosing) {
				qualified = enclosing[i] + "." + qualified
			}
			if _, seen := constants[qualified]; !seen {
				constants[qualified] = value
			}
		}
	}
	return constants
}

// enclosingTypes sono le classi aperte all'offset, dalla più esterna; ignora graffe in stringhe e commenti.
// ponytail: scansione lineare per costante, i file di costanti sono piccoli.
func enclosingTypes(text string, offset int) []string {
	declarations := typeDeclPattern.FindAllStringSubmatchIndex(text[:offset], -1)
	var stack []struct {
		name  string
		depth int
	}
	depth, next := 0, 0
	pending := ""
	for i := 0; i < offset; i++ {
		for next < len(declarations) && declarations[next][0] == i {
			pending = text[declarations[next][2]:declarations[next][3]]
			next++
		}
		switch c := text[i]; {
		case c == '"':
			for i++; i < offset && text[i] != '"'; i++ {
				if text[i] == '\\' {
					i++
				}
			}
		case c == '/' && i+1 < offset && text[i+1] == '/':
			for i < offset && text[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < offset && text[i+1] == '*':
			if end := strings.Index(text[i+2:offset], "*/"); end >= 0 {
				i += end + 3
			} else {
				i = offset
			}
		case c == '{':
			depth++
			if pending != "" {
				stack = append(stack, struct {
					name  string
					depth int
				}{pending, depth})
				pending = ""
			}
		case c == '}':
			if len(stack) > 0 && stack[len(stack)-1].depth == depth {
				stack = stack[:len(stack)-1]
			}
			depth--
		case c == ';':
			pending = ""
		}
	}
	names := make([]string, len(stack))
	for i, entry := range stack {
		names[i] = entry.name
	}
	return names
}

// ResolveConstants sostituisce i marcatori con il valore delle costanti (anche costanti fatte di altre
// costanti). resolved è falso se qualche nome non è nel progetto: quei pezzi restano come `<Nome>`.
func ResolveConstants(path string, constants map[string]string) (string, bool) {
	for range 8 {
		if !HasConstantMarker(path) {
			return path, true
		}
		changed := false
		path = constMarkerPattern.ReplaceAllStringFunc(path, func(marker string) string {
			name := marker[len(constMarkerOpen) : len(marker)-len(constMarkerClose)]
			if value, ok := lookupConstant(constants, name); ok {
				changed = true
				return value
			}
			return marker
		})
		if !changed {
			break
		}
	}
	if !HasConstantMarker(path) {
		return path, true
	}
	return constMarkerPattern.ReplaceAllString(path, "<$1>"), false
}

// lookupConstant prova il nome come scritto, poi senza i qualificatori iniziali (package o import statico).
func lookupConstant(constants map[string]string, name string) (string, bool) {
	for {
		if value, ok := constants[name]; ok {
			return value, true
		}
		_, rest, found := strings.Cut(name, ".")
		if !found {
			return "", false
		}
		name = rest
	}
}
