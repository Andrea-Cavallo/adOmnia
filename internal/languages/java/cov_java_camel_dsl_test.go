package java

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestCovJavaParseCamelYAMLRouteFormsAndRest(t *testing.T) {
	data := []byte(`- routeTemplate:
    id: template
    route:
      from:
        uri: direct:${input}
        steps:
          - to: direct:out
- from:
    uri: direct:standalone
    steps:
      - log: hello
- route:
    id: missing-from
- unknown:
    id: ignored
- just-a-scalar
- rest:
    path: /api
    get:
      - path: /one
        to: direct:one
      - path: /two
        to:
          uri: direct:two
    post: not-a-list
`)
	routes, rest := parseCamelYAML(data)
	if len(routes) != 2 {
		t.Fatalf("routes = %+v, want template and standalone from", routes)
	}
	template := routes[0]
	if template.ID != "template" || !template.Template || template.DSL != "yaml" || template.From != "direct:${input}" || !template.FromDynamic {
		t.Fatalf("route template = %+v", template)
	}
	if len(template.Steps) != 1 || template.Steps[0].URI != "direct:out" || template.Steps[0].Dynamic {
		t.Fatalf("template steps = %+v", template.Steps)
	}
	standalone := routes[1]
	if standalone.ID != "" || standalone.Template || standalone.From != "direct:standalone" || len(standalone.Steps) != 1 || standalone.Steps[0].Label != "hello" {
		t.Fatalf("standalone from = %+v", standalone)
	}
	if len(rest) != 2 {
		t.Fatalf("REST endpoints = %+v, want two GET endpoints", rest)
	}
	for index, want := range []struct {
		path   string
		target string
	}{{"/api/one", "direct:one"}, {"/api/two", "direct:two"}} {
		if rest[index].Method != "GET" || rest[index].Path != want.path || rest[index].Target != want.target {
			t.Errorf("REST endpoint %d = %+v", index, rest[index])
		}
	}
}

func TestCovJavaParseCamelYAMLNestedBranchesAndExpressions(t *testing.T) {
	data := []byte(`- route:
    id: branches
    from:
      uri: direct:start
      steps:
        - to: direct:scalar
        - nullStep:
        - choice:
            steps:
              - log: nested
            when:
              - simple: "${body}"
                steps:
                  - to: direct:when
            otherwise:
              steps:
                - to: direct:otherwise
            doCatch:
              - simple: "catch ${body}"
                steps:
                  - to: direct:catch
            doFinally:
              steps:
                - to: direct:finally
        - setBody:
            simple:
              expression: "body ${id}"
        - 42
- route:
    id: no-steps
    from:
      uri: direct:empty
      steps: not-a-list
`)
	routes, _ := parseCamelYAML(data)
	if len(routes) != 2 {
		t.Fatalf("routes = %+v", routes)
	}
	steps := routes[0].Steps
	if len(steps) != 13 {
		t.Fatalf("steps = %d, want 13: %+v", len(steps), steps)
	}
	wantKinds := []string{"to", "nullStep", "choice", "log", "when", "to", "otherwise", "to", "doCatch", "to", "doFinally", "to", "setBody"}
	wantDepths := []int{0, 0, 0, 1, 1, 2, 1, 2, 1, 2, 1, 2, 0}
	for index := range wantKinds {
		if steps[index].Kind != wantKinds[index] || steps[index].Depth != wantDepths[index] {
			t.Errorf("step %d = %+v, want kind %s depth %d", index, steps[index], wantKinds[index], wantDepths[index])
		}
	}
	if steps[4].Label != "simple: ${body}" || steps[5].URI != "direct:when" {
		t.Fatalf("when branch = %+v", steps[4:6])
	}
	if steps[8].Label != "simple: catch ${body}" || steps[9].URI != "direct:catch" {
		t.Fatalf("catch branch = %+v", steps[8:10])
	}
	if steps[12].Label != "simple: body ${id}" {
		t.Fatalf("mapping expression = %+v", steps[12])
	}
	if len(routes[1].Steps) != 0 {
		t.Fatalf("non-sequence steps = %+v, want none", routes[1].Steps)
	}

	existing := []CamelStep{{Kind: "existing"}}
	if got := yamlSteps(nil, 0, existing); len(got) != 1 || got[0].Kind != "existing" {
		t.Fatalf("nil YAML steps = %+v", got)
	}
	if key, value := singleEntry(nil); key != "" || value != nil {
		t.Fatalf("singleEntry(nil) = %q, %+v", key, value)
	}
	if got := field(nil, "steps"); got != nil {
		t.Fatalf("field(nil) = %+v", got)
	}
}

func TestCovJavaParseCamelYAMLRejectsInvalidDocuments(t *testing.T) {
	for _, data := range []string{"", "route: {}", "- route: ["} {
		routes, rest := parseCamelYAML([]byte(data))
		if routes != nil || rest != nil {
			t.Errorf("parseCamelYAML(%q) = %+v, %+v, want nil, nil", data, routes, rest)
		}
	}
}

func TestCovJavaParseCamelXMLRestRoutesAndNestedText(t *testing.T) {
	data := []byte(`<routes>
  <rest path="/api">
    <get path="/one" to="direct:one"/>
    <post path="/two"><to uri="direct:two"/></post>
    <put path="/three"/>
  </rest>
  <get path="/outside"/>
  <route id="xml">
    <from uri="direct:${input}"/>
    <description>ignored</description>
    <filter>
      <simple>hello <b>world</b></simple>
      <to uri="mock:result"/>
    </filter>
  </route>
</routes>`)
	routes, rest := parseCamelXML(data)
	if len(rest) != 3 {
		t.Fatalf("REST endpoints = %+v, want three inside rest only", rest)
	}
	wantMethods := []string{"GET", "POST", "PUT"}
	wantPaths := []string{"/api/one", "/api/two", "/api/three"}
	wantTargets := []string{"direct:one", "direct:two", ""}
	for index := range wantMethods {
		if rest[index].Method != wantMethods[index] || rest[index].Path != wantPaths[index] || rest[index].Target != wantTargets[index] {
			t.Errorf("REST endpoint %d = %+v", index, rest[index])
		}
	}
	if len(routes) != 1 {
		t.Fatalf("routes = %+v", routes)
	}
	route := routes[0]
	if route.ID != "xml" || route.DSL != "xml" || route.From != "direct:${input}" || !route.FromDynamic {
		t.Fatalf("XML route = %+v", route)
	}
	if len(route.Steps) != 2 || route.Steps[0].Kind != "filter" || route.Steps[0].Label != "simple: hello world" || route.Steps[1].Kind != "to" || route.Steps[1].URI != "mock:result" {
		t.Fatalf("XML steps = %+v", route.Steps)
	}
}

func TestCovJavaXMLTextHandlesTruncationAndMissingAttributes(t *testing.T) {
	decoder := xml.NewDecoder(strings.NewReader(`<simple>unterminated`))
	decoder.Strict = false
	if _, err := decoder.Token(); err != nil {
		t.Fatal(err)
	}
	if got := xmlText(decoder); got != "unterminated" {
		t.Fatalf("truncated XML text = %q", got)
	}
	if got := camelXMLAttr(xml.StartElement{Name: xml.Name{Local: "to"}}, "uri"); got != "" {
		t.Fatalf("missing XML attribute = %q", got)
	}
	routes, rest := parseCamelXML([]byte(`<routes><route>`))
	if len(routes) != 0 || len(rest) != 0 {
		t.Fatalf("truncated XML produced routes %+v and REST %+v", routes, rest)
	}
}
