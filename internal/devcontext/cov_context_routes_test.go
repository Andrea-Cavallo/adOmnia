package devcontext

import "testing"

func TestCovContextRoutesResolveScopedStringLiterals(t *testing.T) {
	got := routesOf(t, `package api
const (
	packagePath = "/package"
	packageDynamic = dynamic()
	packageWithoutValue
)
var (
	packageVar = "/variable"
	packageVarWithoutValue int
)
func register(r *gin.Engine, c chi.Router) {
	r.GET(packagePath, h)
	r.GET(packageVar, h)
	r.GET(packageDynamic, h)
	r.GET(packageWithoutValue, h)
	r.GET(packageVarWithoutValue, h)
	local := "/local"
	r.GET(local, h)
	const localConst = "/const"
	var localVar = "/var"
	r.GET(localConst, h)
	r.GET(localVar, h)
	type localType struct{}
	var groupedA, groupedB string
	groupedA, groupedB = "/a", "/b"
	r.GET(groupedA, h)
	r.GET(groupedB, h)
	first, second := "/first", "/second"
	r.GET(first, h)
	r.GET(second, h)
	dynamicA, dynamicB := one(), two()
	r.GET(dynamicA, h)
	r.GET(dynamicB, h)
	obj.field = "/field"
	r.GET(obj.field, h)
	left, right := "/left"
	r.GET(left, h)
	c.MethodFunc("PUT", "/method-func", h)
	c.Method(dynamicMethod, "/ignored-method", h)
	c.Method("GET", dynamicPath, h)
	factory().GET("/chain", h)
}
`)
	for _, id := range []string{
		"route:GET /package", "route:GET /variable", "route:GET /local",
		"route:GET /const", "route:GET /var", "route:GET /a", "route:GET /b",
		"route:GET /first", "route:GET /second", "route:PUT /method-func", "route:GET /chain",
	} {
		if got[id].ID == "" {
			t.Errorf("missing literal route %s in %v", id, keys(got))
		}
	}
	for _, id := range []string{
		"route:GET /ignored-method", "route:GET /field", "route:GET /left",
		"route:GET /packageDynamic", "route:GET /packageWithoutValue",
	} {
		if got[id].ID != "" {
			t.Errorf("dynamic or unresolved path produced %s", id)
		}
	}
	if len(got) != 11 {
		t.Fatalf("unexpected routes from dynamic values: %v", keys(got))
	}
}

func TestCovContextRoutesIgnoreUnsupportedRegistrationShapes(t *testing.T) {
	tests := map[string]string{
		"mismatched group assignment": `a, b := r.Group("/x")`,
		"selector group assignment":   `obj.group = r.Group("/x")`,
		"non-call group value":        `group := r`,
		"plain group function":        `group := Group("/x")`,
		"bare subrouter":              `group := r.Subrouter()`,
		"functional subrouter":        `group := factory().Subrouter()`,
		"empty group":                 `group := r.Group()`,
		"plain call":                  `handle("/x")`,
		"methods without inner call":  `r.Methods("GET")`,
		"methods without selector":    `factory().Methods("GET")`,
		"methods with short inner":    `r.Handle("/x").Methods("GET")`,
		"dynamic methods path":        `r.HandleFunc(path, h).Methods("GET")`,
		"dynamic method name":         `r.HandleFunc("/x", h).Methods(method)`,
		"route handler not literal":   `r.Route("/x", h)`,
		"dynamic handle pattern":      `r.HandleFunc(path, h)`,
		"dynamic method and path":     `r.Method(method, path, h)`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			got := routesOf(t, "package api\nfunc register(r *gin.Engine) {\n"+body+"\n}\n")
			if len(got) != 0 {
				t.Fatalf("unsupported registration invented routes: %v", keys(got))
			}
		})
	}
}

func TestCovContextRouteWithDynamicNestedPrefixStaysPartial(t *testing.T) {
	got := routesOf(t, `package api
func register(r chi.Router, prefix string) {
	r.Route(prefix, func(r chi.Router) {
		r.Get("/users", listUsers)
	})
}
`)
	route := got["route:GET /users"]
	if route.ID == "" || route.Attrs["partialPrefix"] != "true" {
		t.Fatalf("dynamic nested prefix must remain explicit: %+v", route)
	}
}

func TestCovContextHandlerSelectionPrefersRouteFileAndRejectsAmbiguity(t *testing.T) {
	a, _ := detectGoFile("api/a.go", []byte(`package api
import "github.com/gin-gonic/gin"
type Handler struct{}
func (h *Handler) Status(c *gin.Context) {}
func RegisterA(r *gin.Engine, h *Handler) { r.GET("/a", h.Status) }
`), AdapterHints{})
	b, _ := detectGoFile("api/b.go", []byte(`package api
import "github.com/gin-gonic/gin"
func (h *Handler) Status(c *gin.Context) {}
func RegisterB(r *gin.Engine, h *Handler) { r.GET("/b", h.Status) }
`), AdapterHints{})
	ambiguous, _ := detectGoFile("api/routes.go", []byte(`package api
import "github.com/gin-gonic/gin"
func Register(r *gin.Engine, h *Handler) { r.GET("/ambiguous", h.Status) }
`), AdapterHints{})
	got := byID(linkHandlers(merge(a, b, ambiguous)))
	if route := got["route:GET /a"]; route.Attrs["declFile"] != "api/a.go" || route.Attrs["declName"] != "Handler.Status" {
		t.Errorf("route-file handler did not win: %+v", route.Attrs)
	}
	if route := got["route:GET /b"]; route.Attrs["declFile"] != "api/b.go" || route.Attrs["declName"] != "Handler.Status" {
		t.Errorf("second route-file handler did not win: %+v", route.Attrs)
	}
	if route := got["route:GET /ambiguous"]; route.Attrs["declName"] != "" || route.Attrs["declFile"] != "" {
		t.Errorf("ambiguous handler must stay unlinked: %+v", route.Attrs)
	}
}

func TestCovContextRequestBodyUsesQualifiedDeclaration(t *testing.T) {
	orderA := Entity{Kind: bodyDeclKind, Attrs: map[string]string{
		"name": "Order", "fullName": "demo.a.Order", "fields": `[{"name":"a","type":"string"}]`,
	}}
	orderB := Entity{Kind: bodyDeclKind, Attrs: map[string]string{
		"name": "Order", "fullName": "demo.b.Order", "fields": `[{"name":"b","type":"string"}]`,
	}}
	route := routeEntity("POST", "/orders", ConfidenceInferred, map[string]string{
		"requestBodyType": "demo.b.Order", "declFile": "api/routes.go",
	}, Source{})
	got := byID(linkHandlers([]Entity{route, orderA, orderB}))
	linked := got["route:POST /orders"]
	if linked.Attrs["requestBody"] != `{"b":""}` || linked.Attrs["requestContentType"] != "application/json" {
		t.Fatalf("qualified DTO did not select the matching declaration: %+v", linked.Attrs)
	}

	unknown := routeEntity("POST", "/unknown", ConfidenceInferred, map[string]string{
		"requestBodyType": "demo.c.Order", "declFile": "api/routes.go",
	}, Source{})
	got = byID(linkHandlers([]Entity{unknown, orderA, orderB}))
	if body := got["route:POST /unknown"].Attrs["requestBody"]; body != "" {
		t.Fatalf("unknown qualified DTO must not be guessed: %s", body)
	}
}

func TestCovContextRequestBodySkipsEmptyDeclaration(t *testing.T) {
	empty := Entity{Kind: bodyDeclKind, Attrs: map[string]string{"name": "Empty"}}
	route := routeEntity("POST", "/empty", ConfidenceInferred, map[string]string{
		"requestBodyType": "Empty",
	}, Source{})
	got := byID(linkHandlers([]Entity{route, empty}))
	attrs := got["route:POST /empty"].Attrs
	if attrs["requestBody"] != "" || attrs["requestContentType"] != "" {
		t.Fatalf("empty DTO must not produce a fabricated body: %+v", attrs)
	}
}

func TestCovContextGenericHandlerAndFunctionBodyField(t *testing.T) {
	entities, err := detectGoFile("api/generic.go", []byte(`package api
import "github.com/gin-gonic/gin"
type Generic[T any] struct{}
func (g *Generic[T]) Handle(c *gin.Context) {}
type Payload struct {
	Callback func()
	Duration time.Duration
}
func Register(r *gin.Engine, g *Generic[int]) { r.POST("/generic", g.Handle) }
`), AdapterHints{})
	if err != nil {
		t.Fatal(err)
	}
	var foundHandler, foundBody bool
	for _, entity := range entities {
		switch entity.Kind {
		case handlerDeclKind:
			foundHandler = true
			if entity.Attrs["recv"] != "Generic" {
				t.Errorf("generic receiver = %q, want Generic", entity.Attrs["recv"])
			}
		case bodyDeclKind:
			foundBody = true
			if entity.Attrs["example"] != `{"Callback":null,"Duration":0}` {
				t.Errorf("function and duration fields = %s", entity.Attrs["example"])
			}
		}
	}
	if !foundHandler || !foundBody {
		t.Fatalf("generic handler or body declaration missing: %+v", entities)
	}
	route := byID(linkHandlers(merge(entities)))["route:POST /generic"]
	if route.Attrs["declName"] != "Generic.Handle" {
		t.Fatalf("generic handler link = %+v", route.Attrs)
	}
	if got := primitiveJSON("time.Duration"); got != "0" {
		t.Fatalf("duration JSON example = %q", got)
	}
}
