package java

import "testing"

// La fixture di riferimento è un progetto Maven multimodulo con un'app Camel Spring Boot (Java DSL, REST DSL,
// placeholder da application.properties) e una Camel Quarkus (YAML e XML DSL) con un route ID omonimo.
func TestCamelReferenceFixtureMultimodule(t *testing.T) {
	index := BuildCamelIndex("testdata/camel-multimodule")
	if !index.Detected || len(index.Modules) != 2 {
		t.Fatalf("modules = %+v (the BOM-only aggregator is not an application)", index.Modules)
	}
	runtimes := map[string]string{}
	for _, module := range index.Modules {
		runtimes[module.Root] = module.Runtime + " " + module.Version
	}
	if runtimes["funding-spring"] != "spring-boot 4.14.0" || runtimes["payments-quarkus"] != "quarkus 4.14.0" {
		t.Fatalf("runtimes = %v (the version comes from the parent BOM)", runtimes)
	}

	routes := map[string]CamelRoute{}
	for _, route := range index.Routes {
		routes[route.Key] = route
	}
	// AC-13: lo stesso route ID in due moduli resta due route distinte, senza diagnostica di duplicato.
	if _, ok := routes["funding-spring#funding"]; !ok {
		t.Fatalf("routes = %v", index.Routes)
	}
	if _, ok := routes["payments-quarkus#funding"]; !ok || len(index.Diagnostics) != 0 {
		t.Fatalf("same id in two modules: routes %v, diagnostics %+v", len(routes), index.Diagnostics)
	}

	funding := routes["funding-spring#funding"]
	steps := map[int]CamelStep{}
	for _, step := range funding.Steps {
		steps[step.Line] = step
	}
	if step := steps[15]; step.URI != "direct:saveFunding" || step.Label != "{{funding.save}}" || step.Dynamic || step.Depth != 2 {
		t.Fatalf("placeholder step = %+v (resolved from the base profile, label as written)", step)
	}
	if step := steps[19]; step.URI != "kafka:funding-requests" {
		t.Fatalf("kafka step = %+v (the prod profile must not win)", step)
	}
	if step := steps[17]; !step.Dynamic {
		t.Fatalf("toD step = %+v", step)
	}
	if step := steps[20]; !step.Dynamic {
		t.Fatalf("unknown placeholder must be dynamic, got %+v", step)
	}
	if routes["funding-spring#save"].From != "direct:saveFunding" {
		t.Fatalf("from placeholder = %q", routes["funding-spring#save"].From)
	}

	links := map[string]string{}
	for _, link := range index.Links {
		links[link.From] = link.To
	}
	if links["funding-spring#funding"] != "funding-spring#save" || links["payments-quarkus#funding"] != "payments-quarkus#settle" {
		t.Fatalf("links = %v (Quarkus %%dev profile ignored, direct stays in its module)", links)
	}
	if len(index.Rest) != 1 || index.Rest[0].Route != "funding-spring#funding" {
		t.Fatalf("rest = %+v", index.Rest)
	}
}

func TestCamelPropertiesResolve(t *testing.T) {
	properties := camelProperties{".": {"host": "api"}, "app": {"name": "orders"}}
	cases := []struct {
		uri, want string
		ok        bool
	}{
		{"direct:{{name}}", "direct:orders", true},
		{"http://{{host}}/{{name}}", "http://api/orders", true},
		{"direct:{{missing:fallback}}", "direct:fallback", true},
		{"direct:{{missing}}", "direct:{{missing}}", false},
		{"direct:{{broken", "direct:{{broken", false},
	}
	for _, c := range cases {
		if got, ok := properties.resolve("app", c.uri); got != c.want || ok != c.ok {
			t.Errorf("resolve(%q) = %q, %v; want %q, %v", c.uri, got, ok, c.want, c.ok)
		}
	}
}
