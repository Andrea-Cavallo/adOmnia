package java

import (
	"bytes"
	"encoding/xml"
	"strings"

	"gopkg.in/yaml.v3"
)

// YAML e XML DSL: strutture dichiarative, lette con i parser veri (yaml.Node e encoding/xml) per avere
// le posizioni esatte di ogni passo.

// Chiavi di un passo YAML che contengono rami (liste o mappe con i propri `steps`).
var camelYAMLBranches = map[string]bool{"when": true, "otherwise": true, "doCatch": true, "doFinally": true, "onFallback": true}

// Linguaggi di espressione: in YAML e XML diventano l'etichetta del passo che li contiene.
var camelExpressionLanguages = map[string]bool{"simple": true, "constant": true, "header": true, "exchangeProperty": true, "xpath": true,
	"jsonpath": true, "jq": true, "groovy": true, "method": true, "tokenize": true, "xtokenize": true, "ognl": true, "mvel": true,
	"spel": true, "datasonnet": true, "js": true, "python": true, "variable": true, "expression": true, "csimple": true, "joor": true, "ref": true}

func parseCamelYAML(data []byte) ([]CamelRoute, []CamelRest) {
	var document yaml.Node
	if yaml.Unmarshal(data, &document) != nil || len(document.Content) == 0 || document.Content[0].Kind != yaml.SequenceNode {
		return nil, nil
	}
	var routes []CamelRoute
	var rest []CamelRest
	for _, item := range document.Content[0].Content {
		key, value := singleEntry(item)
		var route CamelRoute
		switch key {
		case "rest":
			rest = append(rest, yamlRest(value)...)
			continue
		case "route", "routeTemplate":
			route = CamelRoute{ID: scalarField(value, "id"), Template: key == "routeTemplate"}
			if key == "routeTemplate" {
				value = field(value, "route")
			}
			value = field(value, "from")
		case "from":
			route = CamelRoute{}
		default:
			continue
		}
		if value == nil {
			continue
		}
		route.DSL, route.Line, route.Column = "yaml", item.Line, item.Column
		route.From = scalarField(value, "uri")
		route.FromDynamic = strings.Contains(route.From, "{{") || strings.Contains(route.From, "${")
		route.Steps = yamlSteps(field(value, "steps"), 0, []CamelStep{})
		routes = append(routes, route)
	}
	return routes, rest
}

// yamlRest legge `- rest: {path: /base, get: [{path: /x, to: direct:y}]}`.
func yamlRest(value *yaml.Node) []CamelRest {
	base := scalarField(value, "path")
	var endpoints []CamelRest
	for verb, method := range camelRestVerbs {
		list := field(value, verb)
		if list == nil || list.Kind != yaml.SequenceNode {
			continue
		}
		for _, item := range list.Content {
			target := scalarField(item, "to")
			if target == "" {
				target = scalarField(field(item, "to"), "uri")
			}
			endpoints = append(endpoints, CamelRest{Method: method, Path: joinRestPath(base, scalarField(item, "path")), Target: target, Line: item.Line, Column: item.Column})
		}
	}
	sortRest(endpoints)
	return endpoints
}

func yamlSteps(list *yaml.Node, depth int, steps []CamelStep) []CamelStep {
	if list == nil || list.Kind != yaml.SequenceNode {
		return steps
	}
	for _, item := range list.Content {
		kind, value := singleEntry(item)
		if kind == "" {
			continue
		}
		steps = append(steps, yamlStep(kind, value, depth, item))
		if value == nil || value.Kind != yaml.MappingNode {
			continue
		}
		for k := 0; k+1 < len(value.Content); k += 2 {
			name, child := value.Content[k].Value, value.Content[k+1]
			switch {
			case name == "steps":
				steps = yamlSteps(child, depth+1, steps)
			case camelYAMLBranches[name] && child.Kind == yaml.SequenceNode:
				for _, branch := range child.Content {
					steps = append(steps, yamlStep(name, branch, depth+1, branch))
					steps = yamlSteps(field(branch, "steps"), depth+2, steps)
				}
			case camelYAMLBranches[name] && child.Kind == yaml.MappingNode:
				steps = append(steps, yamlStep(name, child, depth+1, value.Content[k]))
				steps = yamlSteps(field(child, "steps"), depth+2, steps)
			}
		}
	}
	return steps
}

func yamlStep(kind string, value *yaml.Node, depth int, at *yaml.Node) CamelStep {
	step := CamelStep{Kind: kind, Depth: depth, Line: at.Line, Column: at.Column}
	switch {
	case value == nil:
	case value.Kind == yaml.ScalarNode:
		step.Label = value.Value
	case value.Kind == yaml.MappingNode:
		step.Label = scalarField(value, "uri")
		for k := 0; step.Label == "" && k+1 < len(value.Content); k += 2 {
			if camelExpressionLanguages[value.Content[k].Value] {
				step.Label = value.Content[k].Value + ": " + expressionText(value.Content[k+1])
			}
		}
		if step.Label == "" {
			step.Label = scalarField(value, "ref")
		}
	}
	step.Label = compactLabel(step.Label)
	if camelEndpointSteps[kind] && step.Label != "" {
		step.URI = step.Label
		step.Dynamic = camelAlwaysDynamic[kind] || strings.Contains(step.URI, "${")
	}
	return step
}

func expressionText(node *yaml.Node) string {
	if node.Kind == yaml.ScalarNode {
		return node.Value
	}
	return scalarField(node, "expression")
}

// singleEntry legge una mappa con una sola chiave (`- to: …`), la forma di ogni passo YAML.
func singleEntry(node *yaml.Node) (string, *yaml.Node) {
	if node == nil || node.Kind != yaml.MappingNode || len(node.Content) < 2 {
		return "", nil
	}
	return node.Content[0].Value, node.Content[1]
}

func field(node *yaml.Node, name string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for k := 0; k+1 < len(node.Content); k += 2 {
		if node.Content[k].Value == name {
			return node.Content[k+1]
		}
	}
	return nil
}

func scalarField(node *yaml.Node, name string) string {
	if value := field(node, name); value != nil && value.Kind == yaml.ScalarNode {
		return value.Value
	}
	return ""
}

// Elementi XML che non sono passi del flusso.
var camelXMLIgnored = map[string]bool{"description": true, "routeProperty": true, "templateParameter": true, "property": true}

func parseCamelXML(data []byte) ([]CamelRoute, []CamelRest) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = false
	var routes []CamelRoute
	var rest []CamelRest
	restBase, inRest := "", false
	var route *CamelRoute
	routeDepth, level := 0, 0
	lastStep := -1 // passo a cui assegnare l'espressione figlia
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch element := token.(type) {
		case xml.StartElement:
			level++
			line, column := decoder.InputPos()
			name := element.Name.Local
			switch {
			case name == "rest":
				restBase, inRest = camelXMLAttr(element, "path"), true
			case inRest && route == nil && camelRestVerbs[name] != "":
				rest = append(rest, CamelRest{Method: camelRestVerbs[name], Path: joinRestPath(restBase, camelXMLAttr(element, "path")), Target: camelXMLAttr(element, "to"), Line: line, Column: column})
			case inRest && route == nil && name == "to" && len(rest) > 0 && rest[len(rest)-1].Target == "":
				rest[len(rest)-1].Target = camelXMLAttr(element, "uri")
			case name == "route":
				route = &CamelRoute{DSL: "xml", ID: camelXMLAttr(element, "id"), Line: line, Column: column, Steps: []CamelStep{}}
				routeDepth, lastStep = level, -1
			case route == nil || camelXMLIgnored[name]:
			case name == "from":
				route.From = camelXMLAttr(element, "uri")
				route.FromDynamic = strings.Contains(route.From, "{{") || strings.Contains(route.From, "${")
			case camelExpressionLanguages[name]:
				if lastStep >= 0 && route.Steps[lastStep].Label == "" {
					text := xmlText(decoder)
					level--
					route.Steps[lastStep].Label = compactLabel(name + ": " + text)
				}
			default:
				step := CamelStep{Kind: name, Depth: level - routeDepth - 1, Line: line, Column: column}
				step.Label = camelXMLAttr(element, "uri")
				if step.Label == "" {
					step.Label = camelXMLAttr(element, "ref")
				}
				if camelEndpointSteps[name] && step.Label != "" {
					step.URI = step.Label
					step.Dynamic = camelAlwaysDynamic[name] || strings.Contains(step.URI, "${")
				}
				route.Steps = append(route.Steps, step)
				lastStep = len(route.Steps) - 1
			}
		case xml.EndElement:
			if element.Name.Local == "rest" {
				inRest = false
			}
			if route != nil && level == routeDepth {
				routes = append(routes, *route)
				route = nil
			}
			level--
		}
	}
	return routes, rest
}

func camelXMLAttr(element xml.StartElement, name string) string {
	for _, attr := range element.Attr {
		if attr.Name.Local == name {
			return attr.Value
		}
	}
	return ""
}

// xmlText legge il testo di un elemento fino alla sua chiusura (consumata).
func xmlText(decoder *xml.Decoder) string {
	var text strings.Builder
	for nesting := 1; nesting > 0; {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		switch t := token.(type) {
		case xml.CharData:
			text.Write(t)
		case xml.StartElement:
			nesting++
		case xml.EndElement:
			nesting--
		}
	}
	return strings.TrimSpace(text.String())
}
