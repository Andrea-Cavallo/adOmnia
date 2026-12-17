package java

import (
	"maps"
	"os"
	"strings"
)

// camelProperties sono i valori della configurazione base (senza profilo) per modulo: bastano a risolvere
// `{{name}}` negli URI. Un profilo cambia il valore solo a runtime, quindi non lo si sceglie per l'utente.
type camelProperties map[string]map[string]string

func camelPropertiesOf(projectRoot string, configFiles []string, modules []CamelModule) camelProperties {
	properties := camelProperties{}
	for _, path := range configFiles {
		if profileOf(fileNameOf(path)) != "" {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		module := moduleOf(modules, relativeToRoot(projectRoot, path))
		if properties[module] == nil {
			properties[module] = map[string]string{}
		}
		for _, value := range parseSpringValues(data, path, "", fileNameOf(path)) {
			// Quarkus scrive i profili come `%dev.key`: non sono la configurazione base.
			if !strings.HasPrefix(value.Key, "%") {
				properties[module][value.Key] = value.Value
			}
		}
	}
	return properties
}

// resolve sostituisce ogni `{{key}}` / `{{key:default}}` dell'URI. Se anche un solo placeholder non si
// risolve, l'URI resta com'è e ok è falso: la destinazione allora si decide a runtime.
func (p camelProperties) resolve(module, uri string) (string, bool) {
	if !strings.Contains(uri, "{{") {
		return uri, true
	}
	values := p[module]
	if module != "." && p["."] != nil {
		values = mergedProperties(p["."], values)
	}
	var out strings.Builder
	rest := uri
	for {
		before, after, found := strings.Cut(rest, "{{")
		out.WriteString(before)
		if !found {
			return out.String(), true
		}
		name, tail, closed := strings.Cut(after, "}}")
		if !closed {
			return uri, false
		}
		key, fallback, hasDefault := strings.Cut(name, ":")
		value, known := values[strings.TrimSpace(key)]
		switch {
		case known && !strings.Contains(value, "${") && !strings.Contains(value, "{{"):
			out.WriteString(value)
		case hasDefault:
			out.WriteString(fallback)
		default:
			return uri, false
		}
		rest = tail
	}
}

func mergedProperties(base, module map[string]string) map[string]string {
	merged := maps.Clone(base)
	maps.Copy(merged, module)
	return merged
}

// resolveCamelPlaceholders risolve i placeholder di ingressi e passi prima del collegamento: così
// `to("direct:{{target}}")` arriva alla route giusta, e ciò che non si risolve è marcato dinamico.
func resolveCamelPlaceholders(routes []CamelRoute, rest []CamelRest, properties camelProperties) {
	for i := range routes {
		route := &routes[i]
		if resolved, ok := properties.resolve(route.Module, route.From); ok {
			route.From = resolved
		} else {
			route.FromDynamic = true
		}
		for s := range route.Steps {
			step := &route.Steps[s]
			if step.URI == "" {
				continue
			}
			if resolved, ok := properties.resolve(route.Module, step.URI); ok {
				step.URI = resolved
			} else {
				step.Dynamic = true
			}
		}
	}
	for i := range rest {
		if resolved, ok := properties.resolve(rest[i].Module, rest[i].Target); ok {
			rest[i].Target = resolved
		}
		if resolved, ok := properties.resolve(rest[i].Module, rest[i].Path); ok {
			rest[i].Path = resolved
		}
	}
}
