package devcontext

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/plugins"
	"gopkg.in/yaml.v3"
)

func TestCovContextDetectFileDispatchesManifestsAndWarnings(t *testing.T) {
	tests := []struct {
		name         string
		rel          string
		data         string
		wantID       string
		wantDatabase string
		wantWarning  string
	}{
		{name: "invalid go module", rel: "go.mod", data: "go 1.26\n", wantWarning: "no module directive"},
		{
			name: "application settings", rel: "appsettings.Production.json",
			data:   `{"ConnectionStrings":{"Default":"Server=db;Database=shop;User Id=app"}}`,
			wantID: "datasource:sqlserver@db:1433/shop",
		},
		{
			name: "rails database", rel: "config/database.yml",
			data:         "development:\n  adapter: sqlite3\n  database: local.db\n",
			wantDatabase: "local.db",
		},
		{
			name: "cargo config", rel: ".cargo/config.toml",
			data:   "[env]\nDATABASE_URL=\"postgres://app@localhost:5432/shop\"\n",
			wantID: "datasource:postgres@localhost:5432/shop",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			entities, warnings := detectFile(test.rel, []byte(test.data), nil, AdapterHints{})
			if test.wantWarning != "" {
				if len(warnings) != 1 || !strings.Contains(warnings[0], test.rel) || !strings.Contains(warnings[0], test.wantWarning) {
					t.Fatalf("warnings = %v, want %q for %s", warnings, test.wantWarning, test.rel)
				}
				return
			}
			if len(warnings) != 0 {
				t.Fatalf("unexpected warnings: %v", warnings)
			}
			ids := byID(entities)
			if test.wantID != "" && ids[test.wantID].ID == "" {
				t.Errorf("missing %s in %v", test.wantID, keys(ids))
			}
			if test.wantDatabase != "" {
				found := false
				for _, entity := range entities {
					if entity.Kind == "datasource" && entity.Attrs["database"] == test.wantDatabase {
						found = true
					}
				}
				if !found {
					t.Errorf("datasource %q missing: %+v", test.wantDatabase, entities)
				}
			}
		})
	}
}

func TestCovContextDotenvSkipsMalformedLinesAndDeduplicatesTopics(t *testing.T) {
	entities, err := detectDotenv(".env", []byte("NOT_AN_ASSIGNMENT\n=missing-key\nVALID=ok\nKAFKA_TOPIC=orders\nKAFKA_TOPICS=orders,payments\nOTHER_TOPIC=ignored\n"))
	if err != nil {
		t.Fatal(err)
	}
	ids := byID(entities)
	if ids["envvar:VALID"].Attrs["value"] != "ok" || ids["envvar:"].ID != "" || ids["envvar:NOT_AN_ASSIGNMENT"].ID != "" {
		t.Fatalf("malformed dotenv lines were not skipped: %v", keys(ids))
	}
	topicCount := 0
	for _, entity := range entities {
		if entity.Kind == "topic" {
			topicCount++
		}
	}
	if topicCount != 2 || ids["topic:orders"].ID == "" || ids["topic:payments"].ID == "" || ids["topic:ignored"].ID != "" {
		t.Fatalf("Kafka topics must be scoped and deduplicated: %v", keys(ids))
	}
	if ids["topic:orders"].Sources[0].Line != 4 {
		t.Fatalf("first topic declaration must win: %+v", ids["topic:orders"].Sources)
	}
}

func TestCovContextAdapterHintsRejectIncompleteContributions(t *testing.T) {
	contributions := []plugins.Contribution{
		{Kind: "adapter", AdapterKind: "broker", Broker: "", TopicMethods: []string{"Produce"}, Modules: []string{"example.com/a"}},
		{Kind: "adapter", AdapterKind: "broker", Broker: "pulsar", Modules: []string{"example.com/b"}},
		{Kind: "adapter", AdapterKind: "database", Modules: []string{"example.com/c"}},
		{Kind: "adapter", AdapterKind: "unknown", Modules: []string{"example.com/d"}},
	}
	if hints := HintsFromContributions(contributions); !hints.Empty() {
		t.Fatalf("incomplete adapters must not teach detection: %+v", hints)
	}
}

func TestCovContextConnectionStringVendorSuppliesDefaultPort(t *testing.T) {
	entity, ok := datasourceFromConnectionString("Server=db;Database=app;Provider=MongoDB", "appsettings.json", "Mongo")
	if !ok || entity.Attrs["type"] != "mongodb" || entity.Attrs["port"] != "27017" {
		t.Fatalf("MongoDB ADO.NET defaults = %+v, ok=%v", entity, ok)
	}
}

func TestCovContextRouteEntityInitializesNilAttributes(t *testing.T) {
	route := routeEntity("GET", "/health/", ConfidenceInferred, nil, Source{})
	if route.Attrs["method"] != "GET" || route.Attrs["path"] != "/health" || route.ID != "route:GET /health" {
		t.Fatalf("route entity with nil attrs = %+v", route)
	}
}

func TestCovContextSpringContextPathValidation(t *testing.T) {
	for input, want := range map[string]string{
		"": "", "/": "", "api": "/api", "/api/": "/api", " / ": "",
	} {
		if got := normalizeContextPath(input); got != want {
			t.Errorf("normalizeContextPath(%q) = %q, want %q", input, got, want)
		}
	}
	if got := detectSpringConfig("other.properties", []byte("server.servlet.context-path=/ignored\n")); len(got) != 0 {
		t.Fatalf("non-Spring file produced config: %+v", got)
	}
	if got := detectSpringConfig("application.properties", []byte("server.port=8080\n")); len(got) != 0 {
		t.Fatalf("missing context path produced config: %+v", got)
	}
	configs := []Entity{
		{Attrs: map[string]string{"contextPath": "/one"}},
		{Attrs: map[string]string{"contextPath": "/two"}},
	}
	if got := javaContextPath(configs); got != "" {
		t.Fatalf("conflicting context paths must not be applied: %q", got)
	}
	route := routeEntity("GET", "/gateway/health", ConfidenceInferred, map[string]string{"declFile": "HealthController.java"}, Source{})
	before := route.ID
	applyContextPath(&route, "/gateway")
	if route.ID != before || route.Attrs["path"] != "/gateway/health" || route.Attrs["contextPath"] != "" {
		t.Fatalf("context path was applied twice: %+v", route)
	}
}

func TestCovContextCargoModuleAndConfigValidation(t *testing.T) {
	if entities, err := detectCargoToml("Cargo.toml", []byte("[package]\nversion=\"0.1.0\"\n")); err != nil || len(entities) != 0 {
		t.Fatalf("package without a name must not become a module: %+v, %v", entities, err)
	}
	if got := packageLine([]byte("name=\"orders\"\n")); got != 1 {
		t.Fatalf("missing package header line = %d, want fallback 1", got)
	}
	if got := detectCargoConfig(".cargo/config.toml", []byte("[package]\nname=\"orders\"\n")); len(got) != 0 {
		t.Fatalf("config without [env] produced entities: %+v", got)
	}
	data := []byte("# DATABASE_URL = \"postgres://wrong@localhost:1/wrong\"\n[env]\nPORT = true\n\"DATABASE_URL\" = \"postgres://app@localhost:5432/shop\"\n")
	entities := detectCargoConfig(".cargo/config.toml", data)
	if len(entities) != 1 || entities[0].Attrs["database"] != "shop" {
		t.Fatalf("non-string and commented values must be ignored: %+v", entities)
	}
	if entities[0].Sources[0].Line != 4 {
		t.Fatalf("quoted key source line = %d, want 4", entities[0].Sources[0].Line)
	}
}

func TestCovContextYAMLHelpersValidateNodeKinds(t *testing.T) {
	value := &yaml.Node{Kind: yaml.MappingNode}
	mapping := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "paths"}, value}}
	if documentNode(mapping) != mapping || mappingValue(mapping, "paths") != value {
		t.Fatal("an already-unwrapped mapping node must retain its values")
	}
	if mappingValue(nil, "paths") != nil || mappingValue(&yaml.Node{Kind: yaml.ScalarNode}, "paths") != nil {
		t.Fatal("nil and scalar nodes must not provide mapping values")
	}
}

func TestCovContextPluginAdaptersIgnoreModuleReadFailures(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "go.mod"), 0o755); err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{Root: root, Entities: []Entity{
		entity("module", "app", "app", ConfidenceCertain, nil, Source{"gomod", "go.mod", 1}),
	}}
	contributions := []plugins.Contribution{{
		Kind: "adapter", PluginID: "p", ID: "fw", AdapterKind: "framework", Title: "Framework", Modules: []string{"example.com/fw"},
	}}
	got := WithPluginAdapters(snapshot, contributions)
	if len(got.Entities) != 1 || got.Entities[0].Attrs["origin"] == "plugin" {
		t.Fatalf("unreadable go.mod produced plugin entities: %+v", got.Entities)
	}
}
