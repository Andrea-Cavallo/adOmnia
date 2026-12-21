package golang

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var cov2HTTPFixture = map[string]string{
	"go.mod": `module example.com/api

go 1.23

require (
	github.com/go-chi/chi/v5 v5.0.0
	github.com/gorilla/mux v0.0.0
	github.com/labstack/echo/v4 v4.0.0
	github.com/gofiber/fiber/v2 v2.0.0
	github.com/julienschmidt/httprouter v0.0.0
)

replace github.com/go-chi/chi/v5 => ./third_party/chi

replace github.com/gorilla/mux => ./third_party/mux

replace github.com/labstack/echo/v4 => ./third_party/echo

replace github.com/gofiber/fiber/v2 => ./third_party/fiber

replace github.com/julienschmidt/httprouter => ./third_party/httprouter
`,
	"third_party/chi/go.mod":               "module github.com/go-chi/chi/v5\n\ngo 1.23\n",
	"third_party/chi/chi.go":               "package chi\ntype Router interface {\n Get(path string, h any)\n Post(path string, h any)\n HandleFunc(pattern string, h any)\n Use(m ...any)\n}\ntype Mux struct{}\nfunc NewRouter() *Mux { return &Mux{} }\nfunc (m *Mux) Get(path string, h any) {}\nfunc (m *Mux) Post(path string, h any) {}\nfunc (m *Mux) HandleFunc(pattern string, h any) {}\nfunc (m *Mux) Use(m ...any) {}\nfunc (m *Mux) Route(pattern string, fn func(r Router)) { fn(m) }\n",
	"third_party/mux/go.mod":               "module github.com/gorilla/mux\n\ngo 1.23\n",
	"third_party/mux/mux.go":               "package mux\ntype Router struct{}\ntype Route struct{}\nfunc NewRouter() *Router { return &Router{} }\nfunc (r *Router) HandleFunc(path string, f any) *Route { return &Route{} }\nfunc (r *Router) Handle(path string, h any) *Route { return &Route{} }\nfunc (r *Router) PathPrefix(prefix string) *Route { return &Route{} }\nfunc (r *Route) Subrouter() *Router { return &Router{} }\nfunc (r *Route) Methods(methods ...string) *Route { return r }\nfunc (r *Route) HandlerFunc(f any) *Route { return r }\n",
	"third_party/echo/go.mod":              "module github.com/labstack/echo/v4\n\ngo 1.23\n",
	"third_party/echo/echo.go":             "package echo\ntype Echo struct{}\ntype Group struct{}\nfunc New() *Echo { return &Echo{} }\nfunc (e *Echo) GET(path string, h any, m ...any) {}\nfunc (e *Echo) Any(path string, h any, m ...any) {}\nfunc (e *Echo) Use(m ...any) {}\nfunc (e *Echo) Group(prefix string, m ...any) *Group { return &Group{} }\nfunc (g *Group) GET(path string, h any, m ...any) {}\nfunc (g *Group) Any(path string, h any, m ...any) {}\nfunc (g *Group) Use(m ...any) {}\n",
	"third_party/fiber/go.mod":             "module github.com/gofiber/fiber/v2\n\ngo 1.23\n",
	"third_party/fiber/fiber.go":           "package fiber\ntype App struct{}\ntype Group struct{}\nfunc New() *App { return &App{} }\nfunc (a *App) Get(path string, h any, rest ...any) {}\nfunc (a *App) All(path string, h any, rest ...any) {}\nfunc (a *App) Group(prefix string, rest ...any) *Group { return &Group{} }\nfunc (g *Group) Get(path string, h any, rest ...any) {}\nfunc (g *Group) All(path string, h any, rest ...any) {}\nfunc (g *Group) Use(m ...any) {}\n",
	"third_party/httprouter/go.mod":        "module github.com/julienschmidt/httprouter\n\ngo 1.23\n",
	"third_party/httprouter/httprouter.go": "package httprouter\ntype Param struct{ Key, Value string }\ntype Params []Param\ntype Router struct{}\nfunc New() *Router { return &Router{} }\nfunc (r *Router) GET(path string, handle any) {}\nfunc (r *Router) POST(path string, handle any) {}\n",
	"api/api.go": `package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gofiber/fiber/v2"
	"github.com/gorilla/mux"
	"github.com/julienschmidt/httprouter"
	"github.com/labstack/echo/v4"
)

type Address struct {
	City string ` + "`json:\"city\"`" + `
}

type Order struct {
	ID int64 ` + "`json:\"id\"`" + `
}

type MyErr struct{}

func (MyErr) Error() string { return "e" }

type Deep1 struct { Two Deep2 ` + "`json:\"two\"`" + ` }
type Deep2 struct { Three Deep3 ` + "`json:\"three\"`" + ` }
type Deep3 struct { Four Deep4 ` + "`json:\"four\"`" + ` }
type Deep4 struct { Five Deep5 ` + "`json:\"five\"`" + ` }
type Deep5 struct { Six Deep6 ` + "`json:\"six\"`" + ` }
type Deep6 struct { X int ` + "`json:\"x\"`" + ` }

type Kinds struct {
	Bool       bool           ` + "`json:\"bool\"`" + `
	I          int            ` + "`json:\"i\"`" + `
	I64        int64          ` + "`json:\"i64\"`" + `
	U64        uint64         ` + "`json:\"u64\"`" + `
	F          float64        ` + "`json:\"f\"`" + `
	Raw        []byte         ` + "`json:\"raw\"`" + `
	Arr        [2]string      ` + "`json:\"arr\"`" + `
	Map        map[string]int ` + "`json:\"map\"`" + `
	Any        any            ` + "`json:\"any\"`" + `
	Inline     struct{ V int ` + "`json:\"v\"`" + ` } ` + "`json:\"inline\"`" + `
	Ch         chan int       ` + "`json:\"ch\"`" + `
	At         time.Time      ` + "`json:\"at\"`" + `
	Deep       Deep1          ` + "`json:\"deep\"`" + `
	Skip       string         ` + "`json:\"-\"`" + `
	Rename     string         ` + "`json:\",omitempty\"`" + `
	Default    string
	hidden     string
}

func Auth(next http.Handler) http.Handler { return next }
func handlerFunc(w http.ResponseWriter, r *http.Request) {}
func ProjectRespond(w http.ResponseWriter, v Address) {}

type customHandler interface{ ServeHTTP(http.ResponseWriter, *http.Request) }
type concreteHandler struct{}

func (concreteHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {}
func customHandlerExpr() customHandler { return concreteHandler{} }
func WrapCustom(h customHandler) any { return h }
func WrapInt(n int) any { return n }
func FactoryNonLit() any { return nil }
func HandlerFactory() any {
	return func(w http.ResponseWriter, r *http.Request) {
		var o Order
		_ = json.Unmarshal(nil, &o)
		ProjectRespond(w, Address{})
	}
}
func namedHandlerExpr() http.Handler { return http.HandlerFunc(handlerFunc) }
func dynamic() string { return "x" }
func notConst() string { return "y" }

type S struct{}

func (s *S) Create(w http.ResponseWriter, r *http.Request) {}

func RoutesChi(r *chi.Mux) {
	h := &S{}
	r.Use(Auth)
	r.Get("/plain", h.Create)
	r.Post("/literal", func(w http.ResponseWriter, r *http.Request) {})
	r.HandleFunc("DELETE /del", handlerFunc)
	r.HandleFunc("BADPATTERN", handlerFunc)
	r.HandleFunc("/no-space", handlerFunc)
	r.Route("/api", func(r chi.Router) {
		r.Get("/items", h.Create)
		r.Post("/items", h.Create)
	})
	r.Route(dynamic(), func(r chi.Router) { r.Get("/x", h.Create) })
	r.Get(notConst(), h.Create)
	r.Get("/wrapped", WrapCustom(customHandlerExpr()))
	r.Get("/wrap-int", WrapInt(5))
	r.Get("/nonlit", FactoryNonLit())
	r.Get("/factory", HandlerFactory())
	r.Get("/direct", handlerFunc)
	r.Get("/http-handler", http.HandlerFunc(handlerFunc))
	r.Get("/named-handler", namedHandlerExpr())
	r.Get("/nonhandler-lit", 42)
	r.Get("/actual", h.Create)

	r.Post("/req-any", func(w http.ResponseWriter, r *http.Request) {
		var body any
		_ = json.NewDecoder(r.Body).Decode(&body)
	})
	r.Post("/req-bytes", func(w http.ResponseWriter, r *http.Request) {
		var body []byte
		_ = json.Unmarshal(nil, &body)
	})
	r.Post("/req-error", func(w http.ResponseWriter, r *http.Request) {
		var body MyErr
		_ = json.Unmarshal(nil, &body)
	})
	r.Post("/req-array", func(w http.ResponseWriter, r *http.Request) {
		var body []Order
		_ = json.Unmarshal(nil, &body)
	})
	r.Post("/req-map", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]int
		_ = json.Unmarshal(nil, &body)
	})
	r.Post("/resp-project", func(w http.ResponseWriter, r *http.Request) {
		ProjectRespond(w, Address{})
	})
	r.Post("/resp-array", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]Address{})
	})
	r.Post("/kinds", func(w http.ResponseWriter, r *http.Request) {
		var body Kinds
		_ = json.Unmarshal(nil, &body)
		_ = json.NewEncoder(w).Encode(body)
	})
}

func RoutesMux(r *mux.Router) {
	r.HandleFunc("/mux", handlerFunc).Methods("get", "POST")
	r.Handle("/mux2", http.HandlerFunc(handlerFunc)).Methods("PUT")
	r.HandleFunc("/m", handlerFunc).Methods(dynamic())
	r.HandleFunc("/nomethods", handlerFunc)
	r.HandleFunc(dynamic(), handlerFunc)
	api := r.PathPrefix("/v1").Subrouter()
	api.HandleFunc("/sub", handlerFunc)
	prefix := r.PathPrefix("/ignored")
	_ = prefix
	subBad := r.PathPrefix(dynamic()).Subrouter()
	_ = subBad
	copyRouter := r
	_ = copyRouter
	buf := make([]byte, 0)
	_ = buf
}

func RoutesEcho(e *echo.Echo) {
	g := e.Group("/api")
	g.Use(Auth)
	g.GET("/items", handlerFunc, Auth)
	e.Any("/any", handlerFunc)
	e.GET("/no-const", handlerFunc)
}

func RoutesFiber(a *fiber.App) {
	g := a.Group("/api")
	g.Get("/items", Auth, handlerFunc)
	g.All("/all", handlerFunc)
	a.Get("/x", handlerFunc)
}

func RoutesHTTPRouter(r *httprouter.Router) {
	r.GET("/users/:id", handlerFunc)
	r.POST("/users", func(w http.ResponseWriter, r *http.Request, ps httprouter.Params) {})
}

func RoutesStd(mux *http.ServeMux) {
	mux.HandleFunc("GET /std", handlerFunc)
	mux.Handle("/std2", http.HandlerFunc(handlerFunc))
	mux.HandleFunc("/std3", handlerFunc)
	mux.HandleFunc(dynamic(), handlerFunc)
}
`,
}

//nolint:gocyclo // linear list of independent assertions
func TestCov2ArchitectureAllHTTPFrameworksAndBodies(t *testing.T) {
	files := cov2HTTPFixture
	root, fset, loaded := loadCov2GoModule(t, files)
	read := func(path string) ([]byte, error) {
		if !strings.HasPrefix(filepath.Clean(path), filepath.Join(root, "api")) {
			return nil, os.ErrNotExist
		}
		return os.ReadFile(path)
	}
	report := AnalyzeArchitecture(fset, loaded, read)
	routes := map[string]ArchEntry{}
	var middleware []string
	for _, entry := range report.Entries {
		switch entry.Kind {
		case "http":
			routes[entry.Name] = entry
		case "middleware":
			middleware = append(middleware, entry.Name)
		}
	}
	// Report routes keys only to make failures readable.
	for _, want := range []string{"GET /plain", "POST /literal", "DELETE /del", "GET /api/items", "GET /wrapped", "GET /http-handler"} {
		if _, ok := routes[want]; !ok {
			t.Errorf("missing route %q in %v", want, keysOfArchRoutes(routes))
		}
	}
	// Router-specific assertions.
	if got := routes["GET,POST /mux"]; got.Detail != "gorilla/mux" {
		t.Errorf("mux route = %+v", got)
	}
	if got, ok := routes["PUT /mux2"]; !ok || got.Detail != "gorilla/mux" {
		t.Errorf("mux Handle route = %+v", got)
	}
	if got, ok := routes["/v1/sub"]; !ok || got.Detail != "gorilla/mux" {
		t.Errorf("mux subrouter route = %+v", got)
	}
	if got, ok := routes["/any"]; !ok || got.Detail != "echo" {
		t.Errorf("echo Any route = %+v", got)
	}
	if got, ok := routes["/api/all"]; !ok || got.Detail != "fiber" {
		t.Errorf("fiber route = %+v", got)
	}
	if got, ok := routes["GET /users/:id"]; !ok || got.Detail != "httprouter" {
		t.Errorf("httprouter route = %+v", got)
	}
	if got, ok := routes["GET /std"]; !ok || got.Detail != "net/http" {
		t.Errorf("net/http pattern route = %+v", got)
	}
	if got, ok := routes["GET /api/items"]; !ok || got.Handler == "" {
		t.Errorf("chi route items = %+v", got)
	}
	// chi Route closure parameter prefix resolves handlers.
	for _, entry := range report.Entries {
		if entry.Kind == "http" && entry.Detail == "chi" && entry.Name == "GET /api/items" {
			if entry.Handler != "S.Create" {
				t.Errorf("chi closure handler = %+v", entry)
			}
		}
	}
	// Body shapes.
	bodyOf := func(name string) (ArchBody, ArchBody) {
		entry, ok := routes[name]
		if !ok {
			t.Fatalf("missing route %s", name)
		}
		var req, res ArchBody
		if entry.Request != nil {
			req = *entry.Request
		}
		if entry.Response != nil {
			res = *entry.Response
		}
		return req, res
	}
	if req, _ := bodyOf("POST /req-any"); req.Type != "any" {
		t.Errorf("req-any = %+v", req)
	}
	if req, _ := bodyOf("POST /req-bytes"); req.Type != "" {
		t.Errorf("req-bytes should have no body: %+v", req)
	}
	if req, _ := bodyOf("POST /req-error"); req.Type != "" {
		t.Errorf("req-error should have no body: %+v", req)
	}
	if req, _ := bodyOf("POST /req-array"); req.Type != "" && !req.Array || req.Ref != "Order" {
		t.Errorf("req-array = %+v", req)
	}
	if req, _ := bodyOf("POST /req-map"); req.Type != "map[string]int" {
		t.Errorf("req-map = %+v", req)
	}
	if _, res := bodyOf("POST /resp-project"); res.Ref != "Address" {
		t.Errorf("resp-project = %+v", res)
	}
	if _, res := bodyOf("POST /resp-array"); !res.Array || res.Ref != "Address" {
		t.Errorf("resp-array = %+v", res)
	}
	if req, res := bodyOf("GET /factory"); req.Ref != "Order" || res.Ref != "Address" {
		t.Errorf("factory bodies = %+v %+v", req, res)
	}

	// Middleware entries include Auth from Use.
	foundAuth := false
	for _, name := range middleware {
		if name == "Auth" {
			foundAuth = true
		}
	}
	if !foundAuth {
		t.Errorf("middleware = %v", middleware)
	}

	// Schemas include nested chain and all field kinds.
	schemas := map[string]ArchSchema{}
	for _, schema := range report.Schemas {
		schemas[schema.Name] = schema
	}
	kinds, ok := schemas["Kinds"]
	if !ok {
		t.Fatalf("Kinds schema missing: %v", keysOfArchSchemas(schemas))
	}
	fields := map[string]ArchField{}
	for _, field := range kinds.Fields {
		fields[field.Name] = field
	}
	if fields["bool"].Type != "boolean" || fields["i64"].Format != "int64" || fields["u64"].Format != "int64" || fields["f"].Type != "number" {
		t.Errorf("basic fields = %+v", fields)
	}
	if fields["raw"].Type != "string" || fields["raw"].Format != "byte" {
		t.Errorf("raw field = %+v", fields["raw"])
	}
	if fields["arr"].Type != "array" || fields["arr"].Items != "string" {
		t.Errorf("arr field = %+v", fields["arr"])
	}
	if fields["map"].Type != "object" || fields["any"].Type != "object" || fields["inline"].Ref == "" || fields["ch"].Type != "string" {
		t.Errorf("container fields = map:%+v any:%+v inline:%+v ch:%+v", fields["map"], fields["any"], fields["inline"], fields["ch"])
	}
	if fields["at"].Type != "string" || fields["at"].Format != "date-time" {
		t.Errorf("time field = %+v", fields["at"])
	}
	if _, ok := fields["-"]; ok {
		t.Errorf("json:\"-\" field must be skipped")
	}
	if _, ok := fields["Skip"]; ok {
		t.Errorf("skip field must not be present")
	}
	if _, ok := fields["Default"]; !ok {
		t.Errorf("default field name missing: %+v", fields)
	}
	if fields["Rename"].Required {
		t.Errorf("omitempty field must not be required: %+v", fields["Rename"])
	}
	if _, ok := fields["hidden"]; ok {
		t.Errorf("unexported field must be skipped")
	}
	if _, ok := schemas["Deep4"]; !ok {
		t.Errorf("Deep4 schema missing: %v", keysOfArchSchemas(schemas))
	}
	if _, ok := schemas["Deep5"]; ok {
		t.Errorf("Deep5 is beyond the nesting limit: %v", keysOfArchSchemas(schemas))
	}
}

func keysOfArchRoutes(routes map[string]ArchEntry) []string {
	out := make([]string, 0, len(routes))
	for name := range routes {
		out = append(out, name)
	}
	return out
}

func keysOfArchSchemas(schemas map[string]ArchSchema) []string {
	out := make([]string, 0, len(schemas))
	for name := range schemas {
		out = append(out, name)
	}
	return out
}
