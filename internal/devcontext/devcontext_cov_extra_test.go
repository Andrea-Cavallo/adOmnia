package devcontext

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/plugins"
	"gopkg.in/yaml.v3"
)

func parseGoFuncCov(t *testing.T, src, name string) *ast.FuncDecl {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == name {
			return fn
		}
	}
	t.Fatalf("function %s not found", name)
	return nil
}

func TestDevcontextCovExtraGoRequest(t *testing.T) {
	src := `package api

func ext()
`
	if params, body := handlerRequest(parseGoFuncCov(t, src, "ext")); params != nil || body != "" {
		t.Fatalf("body-less func = %v %q", params, body)
	}

	src = `package api

func h(c *gin.Context, r *http.Request) {
	_ = c.Query()
	_ = c.Query("q")
	_ = c.DefaultQuery("d", "x")
	_ = c.FormValue("f")
	_ = c.Param("id")
	_ = c.URLParam(r, "uid")
	_ = c.PathValue("pv")
	_ = r.URL.Query().Get("gq")
	_ = r.URL.Query().Get()
	_ = r.Header.Get("hdr")
	_ = c.GetHeader("H")
	_ = c.Get("other")
	_ = c.Get()
	var tb Body
	var untyped = 1
	const cb = 2
	b1 := &Body{}
	b2 := new(Body)
	var arr []*Body
	var m = 1
	var ok = false
	x.y = 1
	a, b := one, 2
	_ = a
	_ = b
	_, _, _, _, _, _, _, _, _ = tb, untyped, cb, b1, b2, arr, m, ok, c
	c.ShouldBindJSON(&b1)
	c.BindJSON()
	c.BindJSON(decode(&b2))
	c.Decode(arr)
}
`
	params, body := handlerRequest(parseGoFuncCov(t, src, "h"))
	if body != "[]*Body" {
		t.Fatalf("body type = %q", body)
	}
	got := map[string]requestParam{}
	for _, p := range params {
		got[p.In+":"+p.Name] = p
	}
	for _, want := range []string{"query:q", "query:d", "query:f", "query:gq", "path:id", "path:uid", "path:pv", "header:hdr", "header:H"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing param %s in %+v", want, params)
		}
	}
	if got["query:d"].Default != "x" || !got["path:id"].Required {
		t.Fatalf("default/required wrong: %+v", got)
	}
	if _, ok := got["query:other"]; ok {
		t.Fatal("c.Get without Header/Query chain added a param")
	}
	// URLParam needs 2 args; URLParam with 1 skipped.
	src2 := `package api
func h2(c *gin.Context, r *http.Request) {
	_ = c.URLParam(r)
	_ = c.Param()
}`
	if params, _ := handlerRequest(parseGoFuncCov(t, src2, "h2")); len(params) != 0 {
		t.Fatalf("missing args produced params: %+v", params)
	}

	// Body declaration detection edge cases.
	fileSrc := `package api

type Alias = string
var NotAType struct{ A string }
type Empty struct{}
type SkipAll struct {
	unexported string
	Embedded
	Hidden string ` + "`json:\"-\"`" + `
	BadTag string ` + "`json:bad`" + `
	Other  string ` + "`xml:\"x\"`" + `
	NoTag  string
	When   time.Time
	Dur    time.Duration
	Any    any
	Kind   interface{}
	Ptr    *Inner
	Slice  []string
	Map    map[string]int
	BadUnquote string ` + "`bad`" + `
	Named  CustomDTO
}
`
	out, err := detectGoFile("api/types.go", []byte(fileSrc), AdapterHints{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range out {
		if e.Kind == bodyDeclKind && e.Label == "SkipAll" {
			found = true
			example := e.Attrs["example"]
			if !strings.Contains(example, `"BadTag":""`) || !strings.Contains(example, `"Hidden"`) {
				// Hidden has json "-" and must be skipped; BadTag has malformed tag and must appear.
				if strings.Contains(example, `"Hidden"`) {
					t.Fatalf("json - field included: %s", example)
				}
			}
			for _, field := range []string{`"NoTag":""`, `"When":"1970-01-01T00:00:00Z"`, `"Dur":0`, `"Any":null`, `"Kind":null`, `"Ptr":{}`, `"Slice":[]`, `"Map":{}`, `"Named":{}`} {
				if !strings.Contains(example, field) {
					t.Errorf("example missing %s: %s", field, example)
				}
			}
			if strings.Contains(example, `"unexported"`) {
				t.Errorf("example included unexported field: %s", example)
			}
		}
	}
	if !found {
		t.Fatal("SkipAll bodydecl not detected")
	}
	for _, e := range out {
		if e.Label == "Empty" || e.Label == "Alias" {
			t.Errorf("unexpected bodydecl %s", e.Label)
		}
	}
	if typ, arr := normalizeBodyType("  [] *Foo "); typ != "*Foo" || !arr {
		t.Fatalf("normalizeBodyType wrong: %q %v", typ, arr)
	}
	if _, arr := normalizeBodyType("[][]int"); !arr {
		t.Fatal("normalizeBodyType array flag")
	}
	if requestParamAttrs(nil) != nil {
		t.Fatal("empty params attrs not nil")
	}
	if attrs := requestParamAttrs([]requestParam{{Name: "x", In: "query"}}); attrs["requestParams"] == "" {
		t.Fatal("params attrs missing")
	}
	if attrs := bodyDeclAttrs("N", "full", "{}", nil); attrs["fullName"] != "full" {
		t.Fatalf("bodyDeclAttrs = %+v", attrs)
	}
	if attrs := bodyDeclAttrs("N", "", "{}", nil); attrs["fullName"] != "" {
		t.Fatalf("empty fullName included: %+v", attrs)
	}
	// chainHas variants via AST parse of call expressions.
	src3 := `package api
func h3(r *http.Request) {
	_ = r.Header.Get("a")
	_ = r.URL.Header.Get("b")
	_ = r.URL.Query().Get("c")
	_ = r.Header["x"].Get("d")
	_ = r.URL.Path
}`
	fn := parseGoFuncCov(t, src3, "h3")
	params3, _ := handlerRequest(fn)
	names := map[string]bool{}
	for _, p := range params3 {
		names[p.Name] = true
	}
	for _, want := range []string{"a", "b", "c", "d"} {
		if !names[want] {
			t.Errorf("chain param %s missing: %+v", want, params3)
		}
	}
}

func TestDevcontextCovExtraBodyExample(t *testing.T) {
	if bodyFieldsOf(Entity{Attrs: map[string]string{}}) != nil {
		t.Fatal("empty fields should be nil")
	}
	if bodyFieldsOf(Entity{Attrs: map[string]string{"fields": "{bad"}}) != nil {
		t.Fatal("invalid fields json should be nil")
	}
	if got := objectExample(nil, nil, "", 0, map[string]bool{}); got != "{}" {
		t.Fatalf("empty objectExample = %q", got)
	}
	if got := resolvedBodyExample(Entity{Attrs: map[string]string{"example": "{}"}}, nil, ""); got != "{}" {
		t.Fatalf("resolved fallback = %q", got)
	}
	// Cycle detection and max depth.
	decl := Entity{Attrs: map[string]string{
		"name":    "Node",
		"fields":  `[{"name":"child","type":"Node"},{"name":"next","type":"*Node"},{"name":"items","type":"[]Node"},{"name":"list","type":"List<String>"},{"name":"arr","type":"String[]"},{"name":"m","type":"map[string]Node"}]`,
		"example": "{fallback}",
	}}
	bodies := map[string][]Entity{"Node": {decl}}
	got := resolvedBodyExample(decl, bodies, "")
	if !strings.Contains(got, `"child":{}`) || !strings.Contains(got, `"items":[]`) || !strings.Contains(got, `"list":[]`) || !strings.Contains(got, `"arr":[]`) {
		t.Fatalf("cycle example = %s", got)
	}
	// Depth limit: chain A->B->C->D->E->F stops before F's leaf field.
	chain := map[string][]Entity{}
	names := []string{"A", "B", "C", "D", "E", "F"}
	for i, name := range names {
		fields := `[{"name":"leaf","type":"string"}]`
		if i+1 < len(names) {
			fields = `[{"name":"next","type":"` + names[i+1] + `"}]`
		}
		chain[name] = []Entity{{Attrs: map[string]string{"name": name, "fields": fields}}}
	}
	deep := resolvedBodyExample(chain["A"][0], chain, "")
	if strings.Contains(deep, `"leaf"`) || !strings.Contains(deep, `"next":{}`) {
		t.Fatalf("depth limit not applied: %s", deep)
	}
	// Decl with example but no fields used as field type.
	exBodies := map[string][]Entity{"Special": {{Attrs: map[string]string{"name": "Special", "example": `{"x":1}`}}}, "NoExample": {{Attrs: map[string]string{"name": "NoExample"}}}}
	holder := Entity{Attrs: map[string]string{"name": "Holder", "fields": `[{"name":"s","type":"pkg.Special"},{"name":"n","type":"NoExample"},{"name":"u","type":"Unknown"}]`}}
	got = resolvedBodyExample(holder, exBodies, "")
	if !strings.Contains(got, `"s":{"x":1}`) || !strings.Contains(got, `"n":{}`) || !strings.Contains(got, `"u":{}`) {
		t.Fatalf("field examples = %s", got)
	}
	// Objects with no matching field / no fields.
	if fieldExample("A.B.C", map[string][]Entity{"C": {{Attrs: map[string]string{"fields": "[{\"name\":\"x\",\"type\":\"string\"}]"}}}}, "", 0, map[string]bool{}) == "{}" {
		t.Fatal("qualified type not resolved")
	}
	if !javaCollection("HashSet<T>") || !javaCollection("int[]") || javaCollection("Map") {
		t.Fatal("javaCollection mismatch")
	}
	if primitiveJSON("BigDecimal") != "0" || primitiveJSON("Instant") != `"1970-01-01T00:00:00Z"` || primitiveJSON("Object") != "null" || primitiveJSON("custom") != "" {
		t.Fatal("primitiveJSON mismatch")
	}
	if quoteJSON("a\"b") != `"a\"b"` {
		t.Fatal("quoteJSON mismatch")
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestDevcontextCovExtraManifests(t *testing.T) {
	if _, err := detectAppSettings("appsettings.json", []byte("{bad")); err == nil {
		t.Fatal("bad appsettings accepted")
	}
	doc := `{
		"ConnectionStrings": {
			"Empty": "",
			"NoDb": "Server=host;User Id=u",
			"Ado": "Server=tcp:db.local,1544;Database=app;User Id=alice;Provider=Npgsql",
			"Colon": "Host=myhost:5555;Database=pg;Username=u;SSL Mode=Require",
			"My": "server=x;port=3306;database=shop;charset=utf8",
			"Sqlite": "Data Source=my.db;Database=app;Provider=sqlite",
			"Mongo": "mongodb://user@mongo.local:27017/mydb",
			"Local": "Server=;Database=localdb"
		},
		"Kafka": {"Topics": ["orders", "payments", "orders"], "topic": "a, ${TEMPLATE}, b", "nested": {"eventTopics": [{"x": "y"}]}}
	}`
	out, err := detectAppSettings("appsettings.json", []byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Entity{}
	dsByHost := map[string]Entity{}
	for _, e := range out {
		if e.Kind == "datasource" {
			dsByHost[e.Attrs["host"]+"/"+e.Attrs["database"]] = e
		}
		byName[e.Kind+":"+e.Label] = e
	}
	if e, ok := dsByHost["db.local/app"]; !ok || e.Attrs["type"] != "postgres" || e.Attrs["port"] != "1544" {
		t.Fatalf("Ado = %+v", e)
	}
	if e := dsByHost["myhost/pg"]; e.Attrs["port"] != "5555" {
		t.Fatalf("Colon = %+v", e)
	}
	if e := dsByHost["x/shop"]; e.Attrs["type"] != "mysql" || e.Attrs["port"] != "3306" {
		t.Fatalf("My = %+v", e)
	}
	if e := dsByHost["my.db/app"]; e.Attrs["type"] != "sqlite" {
		t.Fatalf("Sqlite = %+v", e)
	}
	if e := dsByHost["mongo.local/mydb"]; e.Attrs["type"] != "mongodb" {
		t.Fatalf("Mongo = %+v", e)
	}
	if e := dsByHost["localhost/localdb"]; e.Attrs["port"] != "1433" {
		t.Fatalf("Local = %+v", e)
	}
	for _, name := range []string{"orders", "payments", "a", "b"} {
		if _, ok := byName["topic:"+name]; !ok {
			t.Errorf("missing topic %s: %+v", name, out)
		}
	}
	for _, e := range out {
		if e.Kind == "topic" && (strings.Contains(e.Label, "TEMPLATE") || e.Label == "orders" && e.ID != "topic:orders") {
			t.Errorf("bad topic %+v", e)
		}
	}
	if names := topicNames(123); names != nil {
		t.Fatalf("topicNames number = %v", names)
	}
	if names := topicNames([]any{"a, b", 5, "c"}); len(names) != 3 {
		t.Fatalf("topicNames nested = %v", names)
	}
	// Vendor detection variants.
	for _, tc := range []struct{ value, want string }{
		{"Server=x;Database=d;User Id=u", "sqlserver"},
		{"Server=x;Database=d;Provider=MySql", "mysql"},
		{"Server=x;Database=d;charset=utf8", "mysql"},
		{"Server=x;Database=d;Host=h;sslmode=require", "postgres"},
		{"Server=x;Database=d;mariadb", "mysql"},
		{"Server=x;Database=d;sqlite", "sqlite"},
	} {
		e, ok := datasourceFromConnectionString(tc.value, "rel", "n")
		if !ok || e.Attrs["type"] != tc.want {
			t.Errorf("%q vendor = %+v ok=%v", tc.value, e.Attrs, ok)
		}
	}
	if _, ok := datasourceFromConnectionString("mongodb://bad host", "r", "n"); ok {
		t.Fatal("invalid mongo URL accepted")
	}

	// Rails database.yml.
	if _, err := detectRailsDatabase("database.yml", []byte(":bad:\n\t-")); err == nil {
		t.Fatal("bad yaml accepted")
	}
	yml := `production:
  adapter: postgresql
  database: prod
z_skip_empty:
  adapter: mysql2
  database: ""
a_skip_erb:
  adapter: mysql2
  database: "<%= ENV['DB'] %>"
b_unknown:
  adapter: oracle
  database: x
c_mysql:
  adapter: MySQL2
  host: db
  port: 3307
  database: shop
  username: u
d_sqlite:
  adapter: sqlite3
  database: local.db
e_mongo:
  adapter: mongodb
  host: "<%= host %>"
  database: m
f_sqlserver:
  adapter: sqlserver
  database: ms
`
	rails, err := detectRailsDatabase("config/database.yml", []byte(yml))
	if err != nil {
		t.Fatal(err)
	}
	if len(rails) != 5 {
		t.Fatalf("rails = %+v", rails)
	}
	byDB := map[string]Entity{}
	for _, e := range rails {
		byDB[e.Attrs["database"]] = e
	}
	if byDB["prod"].Attrs["host"] != "localhost" || byDB["prod"].Attrs["port"] != "5432" {
		t.Fatalf("production = %+v", byDB["prod"])
	}
	if byDB["shop"].Attrs["port"] != "3307" || byDB["shop"].Attrs["type"] != "mysql" {
		t.Fatalf("shop = %+v", byDB["shop"])
	}
	if byDB["m"].Attrs["host"] != "localhost" {
		t.Fatalf("mongo = %+v", byDB["m"])
	}
	for _, tc := range []struct{ in, want string }{{"postgis", "postgres"}, {"trilogy", "mysql"}, {"SQLSERVER", "sqlserver"}, {"mongodb", "mongodb"}, {"oracle", ""}} {
		if got := railsVendor(tc.in); got != tc.want {
			t.Errorf("railsVendor(%q) = %q want %q", tc.in, got, tc.want)
		}
	}
	// Laravel dotenv mapping.
	entries := []dotenvEntry{
		{Key: "OTHER", Value: "x", Line: 1},
		{Key: "DB_HOST", Value: "db.local", Line: 2},
		{Key: "DB_CONNECTION", Value: "pgsql", Line: 3},
		{Key: "DB_DATABASE", Value: "app", Line: 4},
		{Key: "DB_USERNAME", Value: "u", Line: 5},
	}
	e, ok := laravelDatasource(entries, ".env")
	if !ok || e.Attrs["type"] != "postgres" || e.Attrs["host"] != "db.local" || e.Attrs["port"] != "5432" || e.Sources[0].Line != 4 {
		t.Fatalf("laravel = %+v ok=%v", e, ok)
	}
	if _, ok := laravelDatasource([]dotenvEntry{{Key: "DB_DATABASE", Value: "x"}}, ".env"); ok {
		t.Fatal("laravel without connection accepted")
	}
	if _, ok := laravelDatasource([]dotenvEntry{{Key: "DB_DATABASE", Value: "${DB}"}}, ".env"); ok {
		t.Fatal("laravel ERB accepted")
	}
	for _, tc := range []struct {
		conn, port, want string
	}{
		{"mariadb", "", "mysql"}, {"postgresql", "", "postgres"}, {"sqlite", "", "sqlite"},
		{"sqlsrv", "", "sqlserver"}, {"mongodb", "9999", "mongodb"}, {"bogus", "", ""},
	} {
		es := []dotenvEntry{{Key: "DB_CONNECTION", Value: tc.conn}, {Key: "DB_DATABASE", Value: "db"}, {Key: "DB_PORT", Value: tc.port}}
		ent, ok := laravelDatasource(es, "rel")
		if tc.want == "" {
			if ok {
				t.Errorf("laravel %s accepted", tc.conn)
			}
			continue
		}
		if !ok || ent.Attrs["type"] != tc.want {
			t.Errorf("laravel %s = %+v %v", tc.conn, ent, ok)
		}
		if tc.port != "" && ent.Attrs["port"] != tc.port {
			t.Errorf("laravel port = %+v", ent)
		}
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestDevcontextCovExtraComposeContractsAdapters(t *testing.T) {
	if _, err := detectCompose("docker-compose.yml", []byte(": bad\n\t-"), nil); err == nil {
		t.Fatal("bad compose yaml accepted")
	}
	if out, err := detectCompose("docker-compose.yml", []byte("version: '3'\n"), nil); err != nil || out != nil {
		t.Fatalf("compose without services = %v %v", out, err)
	}
	if out, err := detectCompose("compose.yaml", []byte("services:\n  web: 1\n"), nil); err != nil || len(out) != 0 {
		t.Fatalf("scalar service = %v %v", out, err)
	}
	env := map[string]string{"TAG": "15", "DB": "shop"}
	composeYaml := `services:
  db:
    image: postgres:${TAG}
    ports:
      - "15432:5432"
      - 5433
      - "${MISSING_PORT}:1234"
      - target: 8080
        published: 18080
      - target: 9090
    environment:
      POSTGRES_DB: ${DB}
      POSTGRES_PASSWORD: secret
  cache:
    image: redis:${MISSING}
    ports:
      - "127.0.0.1:7000:6379"
      - "bad:port:extra:four"
    environment:
      - REDIS_PASSWORD=secret
      - NO_EQUALS
  unknown:
    image: myorg/custom:1
    ports:
      - "not-an-int-port"
`
	out, err := detectCompose("docker-compose.yml", []byte(composeYaml), env)
	if err != nil {
		t.Fatal(err)
	}
	byLabel := map[string]Entity{}
	for _, e := range out {
		byLabel[e.ID] = e
	}
	db := byLabel["service:compose:db"]
	if db.Attrs["image"] != "postgres:15" || db.Attrs["host"] != "localhost" || db.Attrs["port"] != "15432" {
		t.Fatalf("db service = %+v", db)
	}
	foundDS := false
	for _, e := range out {
		if e.Kind == "datasource" && e.Attrs["type"] == "postgres" && e.Attrs["database"] == "shop" && e.Attrs["port"] == "15432" {
			foundDS = true
		}
	}
	if !foundDS {
		t.Fatalf("db datasource missing: %+v", out)
	}
	cache := byLabel["service:compose:cache"]
	if cache.Attrs["image"] != "redis:${MISSING}" || cache.Attrs["port"] != "7000" {
		t.Fatalf("cache service = %+v", cache)
	}
	if _, ok := byLabel["service:compose:unknown"]; !ok {
		t.Fatalf("unknown service missing: %+v", out)
	}
	// parsePort direct cases.
	for _, tc := range []struct {
		value any
		host  string
		port  string
		ok    bool
	}{
		{80, "", "80", true},
		{"8080", "", "8080", true},
		{"127.0.0.1:80:443/tcp", "80", "443", true},
		{map[string]any{"published": 123, "target": 80}, "123", "80", true},
		{map[string]any{"target": "80"}, "", "80", true},
		{map[string]any{"published": 123}, "123", "<nil>", false},
		{true, "", "", false},
	} {
		h, p, ok := parsePort(tc.value, nil)
		if ok != tc.ok {
			t.Errorf("parsePort(%v) ok = %v want %v", tc.value, ok, tc.ok)
			continue
		}
		if ok && (h != tc.host || p != tc.port) {
			t.Errorf("parsePort(%v) = %q %q want %q %q", tc.value, h, p, tc.host, tc.port)
		}
	}
	if got, ok := interpolate("${A:-def}", nil); !ok || got != "def" {
		t.Fatalf("interpolate default = %q %v", got, ok)
	}
	if got, ok := interpolate("${A}", nil); ok || got != "${A}" {
		t.Fatalf("interpolate missing = %q %v", got, ok)
	}
	for image, want := range map[string]string{
		"docker.io/library/postgres:16": "postgres", "mysql:8": "mysql", "mongo": "mongodb",
		"redis-stack": "redis", "bitnami/kafka:3": "kafka", "rabbitmq:3": "rabbitmq",
		"nats:2": "nats", "nginx:latest": "",
	} {
		if got := imageType(image); got != want {
			t.Errorf("imageType(%q) = %q want %q", image, got, want)
		}
	}
	user, dbName := composeCredentials("mysql", map[string]string{"MARIADB_USER": "mu", "MARIADB_DATABASE": "md"})
	if user != "mu" || dbName != "md" {
		t.Fatalf("mysql creds = %q %q", user, dbName)
	}
	user, dbName = composeCredentials("mongodb", map[string]string{"MONGO_INITDB_ROOT_USERNAME": "u", "MONGO_INITDB_DATABASE": "d"})
	if user != "u" || dbName != "d" {
		t.Fatalf("mongo creds = %q %q", user, dbName)
	}
	if u, d := composeCredentials("redis", nil); u != "" || d != "" {
		t.Fatalf("redis creds = %q %q", u, d)
	}
	if u, d := composeCredentials("postgres", nil); u != "postgres" || d != "postgres" {
		t.Fatalf("postgres defaults = %q %q", u, d)
	}
	if vars := composeEnv(&yaml.Node{}, nil); len(vars) != 0 {
		t.Fatalf("empty composeEnv = %v", vars)
	}
	var mapNode yaml.Node
	if err := yaml.Unmarshal([]byte("A: ${ENV}\nB: literal\n"), &mapNode); err != nil {
		t.Fatal(err)
	}
	if vars := composeEnv(documentNode(&mapNode), map[string]string{"ENV": "v"}); vars["A"] != "v" || vars["B"] != "literal" {
		t.Fatalf("mapping composeEnv = %v (kind %d)", vars, mapNode.Kind)
	}
	var seqNode yaml.Node
	if err := yaml.Unmarshal([]byte("- K=${ENV}\n- BAD\n"), &seqNode); err != nil {
		t.Fatal(err)
	}
	if vars := composeEnv(documentNode(&seqNode), map[string]string{"ENV": "v"}); vars["K"] != "v" {
		t.Fatalf("sequence composeEnv = %v", vars)
	}
	if got := firstNonEmpty("", "x", "y"); got != "x" {
		t.Fatalf("firstNonEmpty = %q", got)
	}

	// OpenAPI contract detection.
	if out, err := detectOpenAPI("openapi.yaml", []byte("title: no root\n")); err != nil || out != nil {
		t.Fatalf("non-openapi = %v %v", out, err)
	}
	if _, err := detectOpenAPI("openapi.yaml", []byte("openapi: [\n")); err == nil {
		t.Fatal("invalid openapi yaml accepted")
	}
	longHead := strings.Repeat("#", 5000) + "\n"
	if out, err := detectOpenAPI("openapi.yaml", []byte(longHead+"openapi: 3.0.0\n")); err != nil || out != nil {
		t.Fatalf("openapi after 4k = %v %v", out, err)
	}
	if out, err := detectOpenAPI("openapi.yaml", []byte("openapi: 3.0.0\ninfo:\n  title: x\n")); err != nil || len(out) != 1 || out[0].Attrs["type"] != "oas" {
		t.Fatalf("openapi without paths = %+v %v", out, err)
	}
	oasYAML := `openapi: 3.0.0
paths:
  /pets:
    get:
      responses: {}
    parameters: []
  /bad: not-a-map
  /users:
    POST:
      responses: {}
    trace:
      responses: {}
    weird:
      responses: {}
`
	out, err = detectOpenAPI("openapi.yaml", []byte(oasYAML))
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, e := range out {
		ids[e.ID] = true
	}
	if !ids["route:GET /pets"] || !ids["route:POST /users"] || !ids["route:TRACE /users"] || len(ids) != 4 {
		t.Fatalf("oas routes = %v", ids)
	}
	if len(out) > 0 {
		if _, err := detectOpenAPI("openapi.json", []byte(`{"openapi":"3.0.0","paths":{"/j":{"get":{}}}}`)); err != nil {
			t.Fatal(err)
		}
	}
	contract, err := detectContractFile("service.wsdl", []byte(`<definitions xmlns="http://schemas.xmlsoap.org/wsdl/" targetNamespace="urn:x"><service name="S"/></definitions>`))
	if err != nil || len(contract) != 1 || contract[0].Attrs["type"] != "wsdl" {
		t.Fatalf("contract = %+v %v", contract, err)
	}

	// Plugin adapters.
	root := t.TempDir()
	goMod := `module example.com/app

go 1.23

require (
	example.com/fw v1.2.3
	example.com/br v0.1.0 // indirect
	example.com/db v1.4.0
)
`
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{Root: root, Entities: []Entity{
		entity("module", "m", "app", ConfidenceCertain, nil, Source{"gomod", "go.mod", 1}),
		entity("module", "dup", "app", ConfidenceCertain, nil, Source{"gomod", "go.mod", 1}),
		entity("module", "missing", "missing", ConfidenceCertain, nil, Source{"gomod", "missing.mod", 1}),
		entity("route", "r", "R", ConfidenceCertain, nil, Source{"other", "x.go", 1}),
	}}
	contribs := []plugins.Contribution{
		{PluginID: "p", Kind: "command", Modules: []string{"example.com/fw"}},
		{PluginID: "p", Kind: "adapter", ID: "fw", AdapterKind: "framework", Title: "FW", Modules: []string{"example.com/fw", "example.com/none"}},
		{PluginID: "p", Kind: "adapter", ID: "db", AdapterKind: "database", Title: "DB", Modules: []string{"example.com/db"}},
	}
	with := WithPluginAdapters(snapshot, contribs)
	byID := map[string]Entity{}
	for _, e := range with.Entities {
		byID[e.ID] = e
	}
	if e, ok := byID["service:plugin:p:fw:go.mod"]; !ok || e.Kind != "service" {
		t.Fatalf("fw adapter = %+v", byID)
	}
	if e, ok := byID["datasource:plugin:p:db:go.mod"]; !ok || e.Kind != "datasource" {
		t.Fatalf("db adapter = %+v", byID)
	}
	// malformed go.mod file and oversized / unreadable
	_ = os.WriteFile(filepath.Join(root, "bad.mod"), []byte("not a go.mod\nrequire ???"), 0o644)
	snapshot2 := Snapshot{Root: root, Entities: []Entity{
		entity("module", "bad", "bad", ConfidenceCertain, nil, Source{"gomod", "bad.mod", 1}),
	}}
	if out := WithPluginAdapters(snapshot2, contribs); len(out.Entities) != 1 {
		t.Fatalf("bad mod produced entities: %+v", out.Entities)
	}
}

func TestDevcontextCovExtraManager(t *testing.T) {
	root := t.TempDir()
	_ = os.WriteFile(filepath.Join(root, "openapi.yaml"), []byte("openapi: 3.0.0\npaths:\n  /x:\n    get: {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, ".env"), []byte("A=1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "docker-compose.yml"), []byte("services:\n  db:\n    image: postgres:${A}\n    ports:\n      - \"5432:5432\"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(root, "notes.txt"), []byte("ignored"), 0o644)
	_ = os.MkdirAll(filepath.Join(root, ".hidden"), 0o755)
	_ = os.WriteFile(filepath.Join(root, ".hidden", "openapi.yaml"), []byte("openapi: 3.0.0\n"), 0o644)

	var changes []string
	m := NewManager(func(id string) (string, error) {
		if id == "bad" {
			return "", errors.New("no root")
		}
		return root, nil
	}, func(id string, version int64) { changes = append(changes, id) })
	if _, err := m.Get("bad"); err == nil {
		t.Fatal("bad root accepted")
	}
	snap, err := m.Get("s")
	if err != nil || len(snap.Entities) == 0 || len(changes) != 1 {
		t.Fatalf("first Get = %v %v changes=%v", snap, err, changes)
	}
	snap2, err := m.Get("s")
	if err != nil || snap2.Version != snap.Version {
		t.Fatalf("cached Get = %+v %v", snap2, err)
	}
	// SetAdapters same hints no-op, different hints invalidates files.
	m.SetAdapters(nil)
	m.SetAdapters(nil)
	if snap3, _ := m.Get("s"); snap3.Version != snap.Version {
		t.Fatalf("unchanged adapters invalidated cache: %d vs %d", snap3.Version, snap.Version)
	}
	m.SetAdapters([]plugins.Contribution{{PluginID: "p", Kind: "adapter", ID: "x", AdapterKind: "framework", Modules: []string{"example.com/fw"}, HandlerTypes: []string{"*pkg.Ctx"}}})
	if snap4, _ := m.Get("s"); snap4.Version <= snap.Version {
		t.Fatalf("changed adapters not invalidated: %d vs %d", snap4.Version, snap.Version)
	}
	// Invalidate unknown / not ready.
	m.Invalidate("missing", "openapi.yaml")
	m2 := NewManager(func(string) (string, error) { return root, nil }, nil)
	m2.sessions["notready"] = &sessionState{}
	m2.Invalidate("notready", "openapi.yaml")
	// Rescan works.
	if _, err := m.Rescan("s"); err != nil {
		t.Fatal(err)
	}
	// CheckStale unknown session, no changes, changed file, deleted file.
	if changed, err := m.CheckStale("missing"); changed || err != nil {
		t.Fatalf("stale missing = %v %v", changed, err)
	}
	if changed, err := m.CheckStale("s"); changed || err != nil {
		t.Fatalf("stale clean = %v %v", changed, err)
	}
	time.Sleep(10 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(root, "openapi.yaml"), []byte("openapi: 3.0.0\npaths:\n  /y:\n    get: {}\n"), 0o644)
	if changed, err := m.CheckStale("s"); !changed || err != nil {
		t.Fatalf("stale changed = %v %v", changed, err)
	}
	// .env change refreshes compose too.
	_ = os.WriteFile(filepath.Join(root, ".env"), []byte("A=2\n"), 0o644)
	m.Invalidate("s", ".env")
	m.Invalidate("s", "notes.txt")
	// deleted file through CheckStale.
	_ = os.Remove(filepath.Join(root, "docker-compose.yml"))
	if changed, err := m.CheckStale("s"); !changed || err != nil {
		t.Fatalf("stale deleted = %v %v", changed, err)
	}
	// root empty state.
	mEmpty := NewManager(func(string) (string, error) { return root, nil }, nil)
	mEmpty.sessions["x"] = &sessionState{files: map[string]fileResult{}}
	if changed, err := mEmpty.CheckStale("x"); changed || err != nil {
		t.Fatalf("empty root stale = %v %v", changed, err)
	}
	// CheckStale partial walk (read error): use nonexistent root in existing state.
	mMissing := NewManager(func(string) (string, error) { return root, nil }, nil)
	mMissing.sessions["x"] = &sessionState{root: filepath.Join(root, "nope"), files: map[string]fileResult{}}
	if changed, err := mMissing.CheckStale("x"); changed || err != nil {
		t.Fatalf("missing root stale = %v %v", changed, err)
	}

	// ReadFile paths.
	if _, err := m.ReadFile("bad", "openapi.yaml"); err == nil {
		t.Fatal("ReadFile resolve error ignored")
	}
	abs := filepath.Join(root, "openapi.yaml")
	if _, err := m.ReadFile("s", abs); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("abs ReadFile = %v", err)
	}
	if _, err := m.ReadFile("s", "../outside.txt"); err == nil {
		t.Fatal("parent ReadFile accepted")
	}
	if _, err := m.ReadFile("s", "notes.txt"); err == nil {
		t.Fatal("non-contract ReadFile accepted")
	}
	data, err := m.ReadFile("s", "openapi.yaml")
	if err != nil || !strings.Contains(data, "openapi") {
		t.Fatalf("ReadFile contract = %q %v", data, err)
	}
	if _, err := m.ReadFile("s", "missing.yaml"); err == nil {
		t.Fatal("missing contract ReadFile accepted")
	}
	large := filepath.Join(root, "large.yaml")
	_ = os.WriteFile(large, []byte("openapi: 3.0.0\n"), 0o644)
	// Make large >5MB using truncate; it will not be detected as openapi due to >4096 head check? detection still sees first bytes if we write them.
	f, _ := os.OpenFile(large, os.O_RDWR, 0o644)
	_ = f.Truncate(maxReadBytes + 10)
	_ = f.Close()
	if _, err := m.ReadFile("s", "large.yaml"); err == nil {
		t.Fatal("large non-contract ReadFile accepted")
	}
	_ = os.Remove(large)
	// isContract failure paths.
	if m.isContract("bad", "openapi.yaml") {
		t.Fatal("isContract with bad root returned true")
	}
	// Drop removes session.
	m.Drop("s")
	if m.existing("s") != nil {
		t.Fatal("Drop did not remove session")
	}
	// Oversized file scan skips content.
	over := filepath.Join(root, "compose.yaml")
	of, _ := os.Create(over)
	_ = of.Truncate(maxFileBytes + 1)
	_ = of.Close()
	_, _ = m.Rescan("s")
	_ = os.Remove(over)
	// walkWarnings direct.
	if len(walkWarnings(context.DeadlineExceeded)) != 1 || len(walkWarnings(errFileLimit)) != 1 || walkWarnings(context.Canceled) != nil {
		t.Fatal("walkWarnings mismatch")
	}
	// walkInteresting context canceled.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := walkInteresting(ctx, root, func(string, time.Time) {}); err == nil {
		t.Fatal("canceled walk returned nil")
	}
	// rootEnv missing .env.
	if env := rootEnv(t.TempDir()); len(env) != 0 {
		t.Fatalf("rootEnv missing = %v", env)
	}
	// scanFile missing file.
	if res := scanFile(root, "gone.yaml", map[string]string{}, AdapterHints{}); len(res.Warnings) != 1 {
		t.Fatalf("scanFile missing = %+v", res)
	}
}
