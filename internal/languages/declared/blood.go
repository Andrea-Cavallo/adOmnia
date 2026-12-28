package declared

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

// bloodParser reads `blood --json test`: one JSON object on one line, printed when the run ends.
type bloodParser struct{ results []testResult }

func newBloodParser() idetesting.EventParser { return &bloodParser{} }

// bloodSuite is the only suite: a test's full name (`shop.cart.adds one`) is also its rerun target,
// and namespaces cannot be told from dots inside the free-text part.
const bloodSuite = "blood"

// bloodAt is `(main.blood:17)` in a failed assertion and `--> main.blood:16:12` in a compile error.
var bloodAt = regexp.MustCompile(`(?:\(|--> )([^\s()]+\.blood):(\d+)`)

type bloodReport struct {
	OK      bool   `json:"ok"`
	Error   string `json:"error"`
	Message string `json:"message"`
	Choices []struct {
		Name        string `json:"name"`
		Refusal     string `json:"refusal"`
		Cached      bool   `json:"cached"`
		Observation *struct {
			Stop   string `json:"stop"`
			Detail string `json:"detail"`
			Stdout string `json:"stdout"`
			Stderr string `json:"stderr"`
		} `json:"observation"`
	} `json:"choices"`
	Exclusions []bloodNote `json:"exclusions"`
	Refusals   []bloodNote `json:"refusals"`
}

type bloodNote struct {
	Name string `json:"name"`
	Why  string `json:"why"`
}

func (p *bloodParser) Parse(line []byte) (idetesting.Event, bool) {
	var report bloodReport
	if json.Unmarshal(line, &report) != nil {
		return idetesting.Event{}, false
	}
	seen := map[string]bool{}
	add := func(name, outcome, output string) {
		if seen[name] {
			return
		}
		seen[name] = true
		result := testResult{suite: bloodSuite, name: name, outcome: outcome}
		if output = strings.TrimSpace(output); output != "" {
			result.output = output + "\n"
		}
		if match := bloodAt.FindStringSubmatch(output); match != nil && outcome == "fail" {
			line, _ := strconv.Atoi(match[2])
			result.failure = &idetesting.TestLocation{File: match[1], Line: line}
		}
		p.results = append(p.results, result)
	}
	for _, choice := range report.Choices {
		switch seen := choice.Observation; {
		case choice.Refusal != "":
			add(choice.Name, "fail", choice.Refusal)
		case seen == nil && !choice.Cached:
			add(choice.Name, "skip", "")
		case seen == nil:
			add(choice.Name, "pass", "")
		case report.OK || seen.Stop == "Complete":
			add(choice.Name, "pass", seen.Stdout+seen.Stderr)
		default:
			add(choice.Name, "fail", seen.Detail+seen.Stdout+seen.Stderr)
		}
	}
	for _, note := range report.Exclusions {
		add(note.Name, "skip", note.Why)
	}
	// A project that does not load has no choices: its error is a refusal, or a bare message.
	for _, note := range report.Refusals {
		add(note.Name, "fail", note.Why)
	}
	if report.Error != "" {
		add(report.Error, "fail", report.Message)
	}
	return idetesting.Event{}, false
}

func (p *bloodParser) Finish() []idetesting.Event { return resultEvents(p.results) }

// rerunBlood passes the full test name as the target; the tree shows "/" as "∕".
func rerunBlood(name string, args []string) []string {
	return append(append([]string{}, args...), strings.ReplaceAll(name, "∕", "/"))
}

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
