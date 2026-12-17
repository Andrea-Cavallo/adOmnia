package java

import (
	"fmt"
	"strings"
)

// Componenti interni al CamelContext: un producer e un consumer con lo stesso nome sono collegati con
// certezza (nello stesso modulo). Kafka, JMS, HTTP… passano da sistemi esterni e restano senza link.
var camelInternalSchemes = map[string]bool{"direct": true, "seda": true, "vm": true, "direct-vm": true, "disruptor": true, "disruptor-vm": true}

// camelEndpointKey normalizza `direct://name?opts` in `direct:name`; vuota per URI non interni o dinamici.
func camelEndpointKey(uri string) string {
	scheme, rest, ok := strings.Cut(uri, ":")
	if !ok || !camelInternalSchemes[scheme] || strings.Contains(rest, "${") {
		return ""
	}
	rest = strings.TrimPrefix(rest, "//")
	if name, _, found := strings.Cut(rest, "?"); found {
		rest = name
	}
	if rest == "" {
		return ""
	}
	return scheme + ":" + rest
}

// crossModule è vero per i componenti visibili a tutta la JVM: il loro consumer può stare in un altro modulo.
func crossModule(key string) bool {
	return strings.HasPrefix(key, "vm:") || strings.HasPrefix(key, "direct-vm:") || strings.HasPrefix(key, "disruptor-vm:")
}

func consumerKey(module, endpoint string) string {
	if crossModule(endpoint) {
		return endpoint
	}
	return module + "|" + endpoint
}

func linkCamelRoutes(routes []CamelRoute, rest []CamelRest) ([]CamelLink, []CamelDiagnostic) {
	links := []CamelLink{}
	diagnostics := []CamelDiagnostic{}
	consumers := map[string][]int{}
	for i, route := range routes {
		if endpoint := camelEndpointKey(route.From); endpoint != "" && !route.FromDynamic {
			consumers[consumerKey(route.Module, endpoint)] = append(consumers[consumerKey(route.Module, endpoint)], i)
		}
	}
	diagnostics = append(diagnostics, duplicateRouteIDs(routes)...)
	for _, indexes := range consumers {
		if len(indexes) < 2 || strings.HasPrefix(camelEndpointKey(routes[indexes[0]].From), "seda:") {
			continue // seda ammette più consumer (multipleConsumers); direct no
		}
		for _, i := range indexes[1:] {
			route := routes[i]
			diagnostics = append(diagnostics, CamelDiagnostic{Severity: "error", Route: route.Key, File: route.File, Line: route.Line, Column: route.Column,
				Message: fmt.Sprintf("%s is consumed by more than one route (%s and %s): Camel refuses to start", camelEndpointKey(route.From), routes[indexes[0]].ID, route.ID)})
		}
	}
	for _, route := range routes {
		for s, step := range route.Steps {
			endpoint := camelEndpointKey(step.URI)
			if endpoint == "" || step.Dynamic {
				continue
			}
			targets := consumers[consumerKey(route.Module, endpoint)]
			if len(targets) == 0 {
				diagnostics = append(diagnostics, CamelDiagnostic{Severity: "warning", Route: route.Key, File: route.File, Line: step.Line, Column: step.Column,
					Message: fmt.Sprintf("No route in this module consumes %s", endpoint)})
				continue
			}
			links = append(links, CamelLink{From: route.Key, Step: s, To: routes[targets[0]].Key, URI: endpoint})
		}
	}
	for i := range rest {
		if targets := consumers[consumerKey(rest[i].Module, camelEndpointKey(rest[i].Target))]; len(targets) > 0 {
			rest[i].Route = routes[targets[0]].Key
		}
	}
	return links, diagnostics
}

// duplicateRouteIDs segnala gli ID espliciti ripetuti nello stesso modulo (stesso CamelContext).
func duplicateRouteIDs(routes []CamelRoute) []CamelDiagnostic {
	var diagnostics []CamelDiagnostic
	first := map[string]CamelRoute{}
	for _, route := range routes {
		if route.GeneratedID {
			continue
		}
		key := route.Module + "#" + route.ID
		if original, seen := first[key]; seen {
			diagnostics = append(diagnostics, CamelDiagnostic{Severity: "error", Route: route.Key, File: route.File, Line: route.Line, Column: route.Column,
				Message: fmt.Sprintf("Route ID %q is already used in %s:%d", route.ID, original.File, original.Line)})
			continue
		}
		first[key] = route
	}
	return diagnostics
}
