package java

import (
	"strings"
)

// Java DSL: un piccolo lexer (stringhe, text block, char e commenti saltati correttamente) e un parser
// della catena fluente `from(...).a(...).b(...)`. Non è un compilatore: ciò che non si risolve
// staticamente (concatenazioni, variabili, toD) è marcato dinamico, mai inventato.

type camelToken struct {
	kind byte // 'i' identificatore, 's' stringa (valore), 'p' punteggiatura, 'n' altro
	text string
	off  int
}

func lexCamelJava(src string) []camelToken {
	var tokens []camelToken
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case strings.HasPrefix(src[i:], "//"):
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return tokens
			}
			i += end + 4
		case strings.HasPrefix(src[i:], `"""`):
			end := strings.Index(src[i+3:], `"""`)
			if end < 0 {
				return tokens
			}
			tokens = append(tokens, camelToken{'s', strings.TrimSpace(src[i+3 : i+3+end]), i})
			i += end + 6
		case c == '"' || c == '\'':
			start := i
			var value strings.Builder
			for i++; i < len(src) && src[i] != c && src[i] != '\n'; i++ {
				if src[i] == '\\' && i+1 < len(src) {
					i++
				}
				value.WriteByte(src[i])
			}
			i++
			kind := byte('s')
			if c == '\'' {
				kind = 'n'
			}
			tokens = append(tokens, camelToken{kind, value.String(), start})
		case isIdentStart(c):
			start := i
			for i < len(src) && (isIdentStart(src[i]) || (src[i] >= '0' && src[i] <= '9')) {
				i++
			}
			tokens = append(tokens, camelToken{'i', src[start:i], start})
		case c >= '0' && c <= '9':
			start := i
			for i < len(src) && (isIdentStart(src[i]) || (src[i] >= '0' && src[i] <= '9') || src[i] == '.') {
				i++
			}
			tokens = append(tokens, camelToken{'n', src[start:i], start})
		default:
			tokens = append(tokens, camelToken{'p', string(c), i})
			i++
		}
	}
	return tokens
}

func isIdentStart(c byte) bool {
	return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

// Passi che aprono un blocco chiuso da end()/endXxx(), e marcatori di ramo dentro il blocco.
var (
	camelOpeners = map[string]bool{"choice": true, "split": true, "multicast": true, "loop": true, "loopDoWhile": true, "filter": true,
		"doTry": true, "aggregate": true, "loadBalance": true, "circuitBreaker": true, "onCompletion": true, "pipeline": true,
		"idempotentConsumer": true, "resequence": true, "saga": true, "transacted": true, "onException": true}
	camelBranches = map[string]bool{"when": true, "otherwise": true, "doCatch": true, "doFinally": true, "onFallback": true}
	camelEnds     = map[string]bool{"end": true, "endChoice": true, "endDoTry": true, "endCircuitBreaker": true, "endParent": true}
	// Metadati della route: non sono passi del flusso.
	camelRouteMeta = map[string]bool{"routeId": true, "id": true, "description": true, "routeDescription": true, "routeGroup": true,
		"autoStartup": true, "startupOrder": true, "streamCache": true, "noStreamCaching": true, "tracing": true, "messageHistory": true,
		"group": true, "routeProperty": true, "routeConfigurationId": true, "nodePrefixId": true}
	// Passi il cui argomento è la destinazione dello scambio.
	camelEndpointSteps = map[string]bool{"to": true, "toD": true, "toF": true, "wireTap": true, "enrich": true, "pollEnrich": true,
		"inOnly": true, "inOut": true, "recipientList": true, "routingSlip": true, "dynamicRouter": true, "interceptSendToEndpoint": true}
	camelAlwaysDynamic = map[string]bool{"toD": true, "toF": true, "recipientList": true, "routingSlip": true, "dynamicRouter": true}
)

type camelJavaParser struct {
	src       string
	tokens    []camelToken
	constants map[string]string
}

// parseCamelJava estrae route e endpoint REST DSL da un sorgente Java.
func parseCamelJava(src string) ([]CamelRoute, []CamelRest) {
	p := camelJavaParser{src: src, tokens: lexCamelJava(src)}
	p.constants = p.stringConstants()
	var routes []CamelRoute
	var rest []CamelRest
	for i := 0; i < len(p.tokens); i++ {
		token := p.tokens[i]
		if token.kind != 'i' || !p.isCall(i) {
			continue
		}
		switch token.text {
		case "from", "fromF":
			route, end := p.route(i)
			// A standalone Type.from(...) factory is not a RouteBuilder chain.
			if i >= 2 && p.tokens[i-1].text == "." && p.tokens[i-2].kind == 'i' &&
				len(route.Steps) == 0 && route.ID == "" && startsWithCapital(p.tokens[i-2].text) {
				continue
			}
			route.Template = p.inTemplate(i)
			routes = append(routes, route)
			i = end
		case "rest":
			if i == 0 || p.tokens[i-1].text != "." {
				endpoints, end := p.rest(i)
				rest = append(rest, endpoints...)
				i = end
			}
		}
	}
	return routes, rest
}

func startsWithCapital(name string) bool {
	return len(name) > 0 && name[0] >= 'A' && name[0] <= 'Z'
}

func (p *camelJavaParser) isCall(i int) bool {
	return i+1 < len(p.tokens) && p.tokens[i+1].text == "("
}

// stringConstants raccoglie `String NOME = "valore";`: gli URI dichiarati come costanti restano statici.
func (p *camelJavaParser) stringConstants() map[string]string {
	constants := map[string]string{}
	t := p.tokens
	for i := 0; i+4 < len(t); i++ {
		if t[i].text == "String" && t[i+1].kind == 'i' && t[i+2].text == "=" && t[i+3].kind == 's' && t[i+4].text == ";" {
			constants[t[i+1].text] = t[i+3].text
		}
	}
	return constants
}

// inTemplate è vero se la catena che contiene `from` parte da routeTemplate(...).
func (p *camelJavaParser) inTemplate(i int) bool {
	for j := i - 1; j >= 0 && p.tokens[j].text != ";" && p.tokens[j].text != "{" && p.tokens[j].text != "}"; j-- {
		if p.tokens[j].text == "routeTemplate" {
			return true
		}
	}
	return false
}

// closing restituisce l'indice della parentesi che chiude quella aperta in open.
func (p *camelJavaParser) closing(open int) int {
	level := 0
	for j := open; j < len(p.tokens); j++ {
		switch p.tokens[j].text {
		case "(", "[", "{":
			level++
		case ")", "]", "}":
			if level--; level == 0 {
				return j
			}
		}
	}
	return len(p.tokens) - 1
}

// argument è il primo argomento di una chiamata: valore statico se è un letterale o una costante nota.
type camelArgument struct {
	value   string // letterale risolto
	static  bool
	label   string // testo come scritto, accorciato
	literal []string
}

func (p *camelJavaParser) argument(open, close int) camelArgument {
	if close <= open+1 {
		return camelArgument{static: true}
	}
	argument := camelArgument{label: compactLabel(p.src[p.tokens[open+1].off:p.tokens[close].off])}
	inner := p.tokens[open+1 : close]
	// A comma separates destinations, while + joins parts of the same Java string.
	if len(inner)%2 == 0 {
		return argument
	}
	var value strings.Builder
	for k, token := range inner {
		switch {
		case k%2 == 1 && token.text == ",":
			argument.literal = append(argument.literal, value.String())
			value.Reset()
		case k%2 == 1 && token.text == "+":
		case k%2 == 0 && token.kind == 's':
			value.WriteString(token.text)
		case k%2 == 0 && token.kind == 'i' && p.constants[token.text] != "":
			value.WriteString(p.constants[token.text])
		default:
			return camelArgument{label: argument.label}
		}
	}
	argument.literal = append(argument.literal, value.String())
	argument.value, argument.static = argument.literal[0], true
	return argument
}

func compactLabel(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 120 {
		text = text[:117] + "…"
	}
	return text
}

func (p *camelJavaParser) position(i int) (int, int) {
	return lineColumn(p.src, p.tokens[i].off)
}

// route legge `from(...)` e la catena che segue; restituisce l'ultimo token consumato.
func (p *camelJavaParser) route(start int) (CamelRoute, int) {
	route := CamelRoute{DSL: "java", Steps: []CamelStep{}}
	route.Line, route.Column = p.position(start)
	close := p.closing(start + 1)
	from := p.argument(start+1, close)
	route.From, route.FromDynamic = from.value, !from.static || p.tokens[start].text == "fromF"
	if !from.static {
		route.From = from.label
	}
	var stack []bool // true = frame di ramo (when/otherwise…), false = blocco
	j := close + 1
	for j+2 < len(p.tokens) && p.tokens[j].text == "." && p.tokens[j+1].kind == 'i' && p.tokens[j+2].text == "(" {
		name, open := p.tokens[j+1].text, j+2
		close = p.closing(open)
		argument := p.argument(open, close)
		switch {
		case name == "routeId" && argument.static:
			route.ID = argument.value
		case camelRouteMeta[name]:
		case camelEnds[name]:
			if len(stack) > 0 && stack[len(stack)-1] {
				stack = stack[:len(stack)-1]
			}
			if name != "endChoice" && len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case camelBranches[name]:
			if len(stack) > 0 && stack[len(stack)-1] {
				stack = stack[:len(stack)-1]
			}
			route.Steps = append(route.Steps, p.step(name, argument, len(stack), j+1))
			stack = append(stack, true)
		default:
			route.Steps = append(route.Steps, p.steps(name, argument, len(stack), j+1)...)
			if camelOpeners[name] {
				stack = append(stack, false)
			}
		}
		j = close + 1
	}
	return route, j - 1
}

func (p *camelJavaParser) steps(name string, argument camelArgument, depth, at int) []CamelStep {
	if !camelEndpointSteps[name] || len(argument.literal) < 2 {
		return []CamelStep{p.step(name, argument, depth, at)}
	}
	steps := make([]CamelStep, 0, len(argument.literal))
	for _, uri := range argument.literal {
		steps = append(steps, p.step(name, camelArgument{value: uri, static: true, label: uri}, depth, at))
	}
	return steps
}

func (p *camelJavaParser) step(name string, argument camelArgument, depth, at int) CamelStep {
	step := CamelStep{Kind: name, Label: argument.label, Depth: depth}
	step.Line, step.Column = p.position(at)
	if camelEndpointSteps[name] {
		step.Dynamic = camelAlwaysDynamic[name] || !argument.static || strings.Contains(argument.value, "${")
		if argument.static {
			step.URI, step.Label = argument.value, argument.value
		}
	}
	return step
}

var camelRestVerbs = map[string]string{"get": "GET", "post": "POST", "put": "PUT", "delete": "DELETE", "patch": "PATCH", "head": "HEAD", "options": "OPTIONS"}

// rest legge `rest("/base").get("/x").to("direct:y").post()...`: ogni verbo è un endpoint.
func (p *camelJavaParser) rest(start int) ([]CamelRest, int) {
	close := p.closing(start + 1)
	base := p.argument(start+1, close).value
	var endpoints []CamelRest
	j := close + 1
	for j+2 < len(p.tokens) && p.tokens[j].text == "." && p.tokens[j+1].kind == 'i' && p.tokens[j+2].text == "(" {
		name, open := p.tokens[j+1].text, j+2
		close = p.closing(open)
		argument := p.argument(open, close)
		if method, ok := camelRestVerbs[name]; ok {
			endpoint := CamelRest{Method: method, Path: joinRestPath(base, argument.value)}
			endpoint.Line, endpoint.Column = p.position(j + 1)
			endpoints = append(endpoints, endpoint)
		} else if name == "to" && argument.static && len(endpoints) > 0 {
			endpoints[len(endpoints)-1].Target = argument.value
		}
		j = close + 1
	}
	return endpoints, j - 1
}

func joinRestPath(base, path string) string {
	joined := strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
	if joined != "/" {
		joined = strings.TrimRight(joined, "/")
	}
	if !strings.HasPrefix(joined, "/") {
		joined = "/" + joined
	}
	return joined
}
