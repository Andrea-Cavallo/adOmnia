package python

import (
	"reflect"
	"testing"
)

func TestCovPythonDjangoEndpointsParseStaticRoutes(t *testing.T) {
	tests := []struct {
		name string
		line string
		want []HTTPEndpoint
	}{
		{
			name: "converter and handler",
			line: `path("items/<int:pk>/", views.item_detail, name="item")`,
			want: []HTTPEndpoint{{Method: "ANY", Path: "/items/{pk}/", Handler: "views.item_detail", Line: 7}},
		},
		{
			name: "empty root",
			line: `path("", views.index)`,
			want: []HTTPEndpoint{{Method: "ANY", Path: "/", Handler: "views.index", Line: 7}},
		},
		{
			name: "regex named group",
			line: `re_path(r"^orders/(?P<id>[0-9]+)/$", views.orders)`,
			want: []HTTPEndpoint{{Method: "ANY", Path: "/orders/{id}/", Handler: "views.orders", Line: 7}},
		},
		{
			name: "legacy string handler stays unresolved",
			line: `url(r"^legacy/$", "views.legacy")`,
			want: []HTTPEndpoint{{Method: "ANY", Path: "/legacy/", Line: 7}},
		},
		{name: "dynamic path", line: `path(route_path, views.dynamic)`},
		{name: "include is not an endpoint", line: `path("api/", include("api.urls"))`},
		{name: "unrelated statement", line: `print("path(")`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := djangoEndpoints(test.line, 7); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("djangoEndpoints(%q) = %+v, want %+v", test.line, got, test.want)
			}
		})
	}
}

func TestCovPythonDjangoPathNormalizesConverters(t *testing.T) {
	tests := map[string]string{
		"items/<int:pk>/":  "/items/{pk}/",
		"/already/<slug>/": "/already/{slug}/",
		"<pk>":             "/{pk}",
		"":                 "/",
	}
	for path, want := range tests {
		if got := djangoPath(path); got != want {
			t.Errorf("djangoPath(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestCovPythonRouterPrefixesIgnoreDocstringUnknownAndDuplicates(t *testing.T) {
	source := `router = APIRouter(prefix="/own")
"""
app.include_router(router, prefix="/doc")
"""
app.include_router(unknown, prefix="/ignored")
app.include_router(router, prefix="/first")
app.include_router(router, prefix="/second")
`
	prefixes := routerPrefixes(scanPythonLines(source))
	if len(prefixes) != 1 || prefixes["router"] != "/first/own" {
		t.Fatalf("router prefixes: %+v", prefixes)
	}
}

func TestCovPythonDecoratedFunctionNameStopsAtInvalidLines(t *testing.T) {
	lines := []pythonLine{
		{text: `@app.get("/x")`, code: true},
		{text: "inside a docstring", code: false},
	}
	if got := decoratedFunctionName(lines, 0); got != "" {
		t.Fatalf("function crossed a non-code line: %q", got)
	}
	late := make([]pythonLine, 10)
	for index := range late {
		late[index] = pythonLine{text: "@decorator", code: true}
	}
	if got := decoratedFunctionName(late, 0); got != "" {
		t.Fatalf("function exceeded the decorator scan window: %q", got)
	}
}
