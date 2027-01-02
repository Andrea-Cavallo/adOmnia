package declared

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	// @http.get(path: "/{id}") and @http.get("/{id}") on a service operation
	bloodMarker  = regexp.MustCompile(`@http\.(get|post|put|patch|delete|head|options|query|trace|mount)\s*\(\s*(?:[^")]*\bpath\s*:\s*)?"([^"]*)"`)
	bloodService = regexp.MustCompile(`^(?:pub\s+|priv\s+)?service\s+(\w+)`)
	bloodFn      = regexp.MustCompile(`\bfn\s+(\w+)`)
	bloodMounted = regexp.MustCompile(`\bAt<(?:\w+\.)*?(\w+)\.Http\.Routes>`)
	// b.add(.Get, "/x", 0) and b.add_with_plan(http.Method.Get, "/x", …) of a hand-written router
	bloodAdd  = regexp.MustCompile(`\.add(?:_with_plan)?\(\s*(?:http\.Method)?\.(\w+)\s*,\s*"(/[^"]*)"`)
	bloodRest = regexp.MustCompile(`\*(\w+)`)
)

// bloodEndpoints reads services with HTTP markers and hand-written routers. A service mounted in the
// same file gets the mount's prefix; one mounted from another file keeps its own paths.
func bloodEndpoints(rel, text string) []Endpoint {
	router := strings.Contains(text, "http.RouterBuilder")
	if strings.HasSuffix(path.Base(rel), "_tests.blood") || (!router && !strings.Contains(text, "@http.")) {
		return nil
	}
	type mount struct{ service, prefix string }
	routes := map[string][]Endpoint{}
	mounts := map[string][]mount{} // by mounted service
	var services []string
	service, prefix, unnamed := "", "", -1
	for index, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "//") {
			continue
		}
		if match := bloodService.FindStringSubmatch(line); match != nil {
			service, prefix, unnamed = match[1], "", -1
		}
		if match := bloodMarker.FindStringSubmatch(line); match != nil {
			prefix, unnamed = "", -1
			if match[1] == "mount" {
				prefix = match[2]
			} else {
				unnamed = len(routes[service])
				routes[service] = append(routes[service], Endpoint{Method: strings.ToUpper(match[1]), Path: match[2], Line: index + 1})
			}
		}
		if match := bloodFn.FindStringSubmatch(line); match != nil && unnamed >= 0 {
			routes[service][unnamed].Handler, unnamed = service+"."+match[1], -1
		}
		if match := bloodMounted.FindStringSubmatch(line); match != nil && prefix != "" {
			mounts[match[1]], prefix = append(mounts[match[1]], mount{service, prefix}), ""
		}
		if match := bloodAdd.FindStringSubmatch(line); match != nil && router {
			routes[""] = append(routes[""], Endpoint{Method: strings.ToUpper(match[1]), Path: match[2], Line: index + 1})
		}
		if len(routes[service]) == 1 && !slices.Contains(services, service) {
			services = append(services, service)
		}
	}
	if len(routes[""]) > 0 && !slices.Contains(services, "") {
		services = append(services, "")
	}
	const maxMountDepth = 8 // services that mount each other never end
	var prefixes func(name string, depth int) []string
	prefixes = func(name string, depth int) []string {
		if len(mounts[name]) == 0 || depth == maxMountDepth {
			return []string{""}
		}
		var out []string
		for _, parent := range mounts[name] {
			for _, outer := range prefixes(parent.service, depth+1) {
				out = append(out, joinRoute(outer, parent.prefix))
			}
		}
		return out
	}
	var out []Endpoint
	for _, name := range services {
		for _, base := range prefixes(name, 0) {
			for _, endpoint := range routes[name] {
				endpoint.Path = joinRoute(base, bloodRest.ReplaceAllString(endpoint.Path, "{$1}"))
				endpoint.Language, endpoint.Framework = "blood", "blood-http"
				out = append(out, endpoint)
			}
		}
	}
	return out
}
