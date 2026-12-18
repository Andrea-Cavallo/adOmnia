package java

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCamelFile(t *testing.T, root, rel, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const camelQuarkusPom = `<project>
  <properties><camel.version>4.14.0</camel.version></properties>
  <dependencies>
    <dependency><groupId>org.apache.camel.quarkus</groupId><artifactId>camel-quarkus-kafka</artifactId></dependency>
    <dependency><groupId>org.apache.camel</groupId><artifactId>camel-direct</artifactId><version>${camel.version}</version></dependency>
  </dependencies>
</project>`

const fundingRoute = `package com.acme;

import org.apache.camel.builder.RouteBuilder;

public class FundingRoute extends RouteBuilder {
    private static final String SAVE = "direct:saveFunding";

    @Override
    public void configure() {
        // from("direct:commented") is not a route
        rest("/funding").post().to("direct:funding");

        from("direct:funding")
            .routeId("funding")
            .bean("fundingValidator", "validate")
            .choice()
                .when(header("type").isEqualTo("big"))
                    .to(SAVE)
                .otherwise()
                    .to("direct:" + target())
            .end()
            .to("kafka:funding-requests")
            .toD("http://{{host}}/${header.id}");

        from(SAVE).routeId("save").log("saved \"${body}\"");
    }
}
`

func TestCamelJavaDSLRoutesStepsAndLinks(t *testing.T) {
	root := t.TempDir()
	writeCamelFile(t, root, "pom.xml", camelQuarkusPom)
	writeCamelFile(t, root, "src/main/java/com/acme/FundingRoute.java", fundingRoute)

	index := BuildCamelIndex(root)
	if !index.Detected || len(index.Modules) != 1 {
		t.Fatalf("detection: %+v", index.Modules)
	}
	module := index.Modules[0]
	if module.Runtime != "quarkus" || module.Version != "4.14.0" || strings.Join(module.Components, ",") != "direct,kafka" {
		t.Fatalf("module = %+v", module)
	}
	if len(index.Routes) != 2 {
		t.Fatalf("routes = %+v", index.Routes)
	}
	funding := index.Routes[0]
	if funding.ID != "funding" || funding.From != "direct:funding" || funding.Line != 13 {
		t.Fatalf("funding route = %+v", funding)
	}
	var kinds []string
	for _, step := range funding.Steps {
		kinds = append(kinds, step.Kind+":"+string(rune('0'+step.Depth)))
	}
	if got := strings.Join(kinds, " "); got != "bean:0 choice:0 when:1 to:2 otherwise:1 to:2 to:0 toD:0" {
		t.Fatalf("steps = %s", got)
	}
	if step := funding.Steps[3]; step.URI != "direct:saveFunding" || step.Dynamic {
		t.Fatalf("constant URI not resolved: %+v", step)
	}
	if step := funding.Steps[5]; !step.Dynamic || step.URI != "" {
		t.Fatalf("concatenated URI must be dynamic, not invented: %+v", step)
	}
	if !funding.Steps[7].Dynamic {
		t.Fatal("toD must be dynamic")
	}
	if save := index.Routes[1]; save.From != "direct:saveFunding" || save.ID != "save" {
		t.Fatalf("save route = %+v", save)
	}
	if len(index.Links) != 1 || index.Links[0].To != ".#save" || index.Links[0].Step != 3 {
		t.Fatalf("links = %+v", index.Links)
	}
	if len(index.Rest) != 1 || index.Rest[0].Method != "POST" || index.Rest[0].Path != "/funding" || index.Rest[0].Route != ".#funding" {
		t.Fatalf("rest = %+v", index.Rest)
	}
	if len(index.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", index.Diagnostics)
	}
}

func TestCamelYAMLAndXMLDSL(t *testing.T) {
	root := t.TempDir()
	writeCamelFile(t, root, "pom.xml", `<project><dependencies><dependency><groupId>org.apache.camel.springboot</groupId><artifactId>camel-spring-boot-starter</artifactId><version>4.10.2</version></dependency></dependencies></project>`)
	writeCamelFile(t, root, "src/main/resources/camel/orders.camel.yaml", `- route:
    id: orders
    from:
      uri: timer:tick
      steps:
        - setBody:
            simple: "order ${id}"
        - choice:
            when:
              - simple: "${body} contains 'x'"
                steps:
                  - to: direct:audit
            otherwise:
              steps:
                - to:
                    uri: log:other
`)
	writeCamelFile(t, root, "src/main/resources/camel/audit.xml", `<routes xmlns="http://camel.apache.org/schema/spring">
  <route id="audit">
    <from uri="direct:audit"/>
    <filter>
      <simple>${header.keep}</simple>
      <to uri="mock:kept"/>
    </filter>
  </route>
</routes>`)

	index := BuildCamelIndex(root)
	if index.Modules[0].Runtime != "spring-boot" || index.Modules[0].Version != "4.10.2" {
		t.Fatalf("module = %+v", index.Modules[0])
	}
	routes := map[string]CamelRoute{}
	for _, route := range index.Routes {
		routes[route.ID] = route
	}
	orders, audit := routes["orders"], routes["audit"]
	if orders.DSL != "yaml" || orders.From != "timer:tick" || len(orders.Steps) != 6 {
		t.Fatalf("orders = %+v", orders)
	}
	if step := orders.Steps[3]; step.Kind != "to" || step.URI != "direct:audit" || step.Depth != 2 {
		t.Fatalf("yaml branch step = %+v", step)
	}
	if orders.Steps[0].Label != "simple: order ${id}" || orders.Steps[5].URI != "log:other" {
		t.Fatalf("yaml labels = %+v", orders.Steps)
	}
	if audit.DSL != "xml" || audit.From != "direct:audit" || len(audit.Steps) != 2 || audit.Steps[0].Label != "simple: ${header.keep}" || audit.Steps[1].Depth != 1 {
		t.Fatalf("audit = %+v", audit)
	}
	if len(index.Links) != 1 || index.Links[0].From != orders.Key || index.Links[0].To != audit.Key {
		t.Fatalf("links = %+v", index.Links)
	}
}

func TestCamelModulesKeepRouteIdentityAndReportProblems(t *testing.T) {
	root := t.TempDir()
	writeCamelFile(t, root, "pom.xml", `<project><properties><v>4.8.0</v></properties><dependencyManagement><dependencies><dependency><groupId>org.apache.camel</groupId><artifactId>camel-bom</artifactId><version>${v}</version></dependency></dependencies></dependencyManagement></project>`)
	route := func(id, extra string) string {
		return "import org.apache.camel.builder.RouteBuilder;\nclass R extends RouteBuilder { public void configure() { from(\"direct:in\").routeId(\"" + id + "\").to(\"direct:missing\");" + extra + " } }"
	}
	for _, module := range []string{"a", "b"} {
		writeCamelFile(t, root, module+"/pom.xml", `<project><dependencies><dependency><groupId>org.apache.camel</groupId><artifactId>camel-main</artifactId></dependency></dependencies></project>`)
	}
	writeCamelFile(t, root, "a/src/main/java/R.java", route("same", ` from("direct:in").routeId("same");`))
	writeCamelFile(t, root, "b/src/main/java/R.java", route("same", ""))

	index := BuildCamelIndex(root)
	if len(index.Modules) != 2 || index.Modules[0].Version != "4.8.0" || index.Modules[0].Runtime != "main" {
		t.Fatalf("modules = %+v", index.Modules)
	}
	keys := map[string]bool{}
	for _, route := range index.Routes {
		keys[route.Key] = true
	}
	if len(index.Routes) != 3 || !keys["a#same"] || !keys["b#same"] || !keys["a#same~2"] {
		t.Fatalf("route keys = %v", keys)
	}
	var messages []string
	for _, diagnostic := range index.Diagnostics {
		messages = append(messages, diagnostic.Severity+": "+diagnostic.Message)
	}
	joined := strings.Join(messages, "\n")
	for _, want := range []string{`error: Route ID "same" is already used`, "error: direct:in is consumed by more than one route", "warning: No route in this module consumes direct:missing"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing diagnostic %q in:\n%s", want, joined)
		}
	}
	if strings.Count(joined, "already used") != 1 {
		t.Errorf("the same ID in two modules is not a duplicate:\n%s", joined)
	}
}

func TestNonCamelProjectIsNotDetected(t *testing.T) {
	root := t.TempDir()
	writeCamelFile(t, root, "pom.xml", `<project><dependencies><dependency><groupId>org.springframework.boot</groupId><artifactId>spring-boot-starter-web</artifactId></dependency></dependencies></project>`)
	writeCamelFile(t, root, "src/main/java/App.java", `class App { void from(String s) {} void run() { from("direct:x"); } }`)
	if index := BuildCamelIndex(root); index.Detected || len(index.Routes) != 0 {
		t.Fatalf("non-Camel project detected: %+v", index)
	}
}

// Un progetto Camel Quarkus dichiara la piattaforma Quarkus, non Camel: la versione di Camel (per il catalogo)
// si legge dal BOM della piattaforma già scaricato nella repository Maven locale.
func TestCamelQuarkusVersionFromLocalPlatformBOM(t *testing.T) {
	home := t.TempDir()
	previous := osHomeDir
	osHomeDir = func() (string, error) { return home, nil }
	t.Cleanup(func() { osHomeDir = previous })
	root := t.TempDir()
	writeCamelFile(t, root, "pom.xml", `<project>
  <properties><quarkus.platform.version>3.40.2</quarkus.platform.version></properties>
  <dependencyManagement><dependencies>
    <dependency><groupId>io.quarkus.platform</groupId><artifactId>quarkus-camel-bom</artifactId><version>${quarkus.platform.version}</version><type>pom</type><scope>import</scope></dependency>
  </dependencies></dependencyManagement>
  <dependencies>
    <dependency><groupId>org.apache.camel.quarkus</groupId><artifactId>camel-quarkus-timer</artifactId></dependency>
    <dependency><groupId>org.apache.camel.quarkus</groupId><artifactId>camel-quarkus-debug</artifactId></dependency>
  </dependencies>
  <build><plugins><plugin><groupId>org.apache.camel</groupId><artifactId>camel-maven-plugin</artifactId></plugin></plugins></build>
</project>`)
	if version := BuildCamelIndex(root).Modules[0].Version; version != "" {
		t.Fatalf("without the BOM in the local repository the version stays unknown, got %q", version)
	}
	writeCamelFile(t, home, ".m2/repository/io/quarkus/platform/quarkus-camel-bom/3.40.2/quarkus-camel-bom-3.40.2.pom",
		"<project><dependencyManagement><dependencies><dependency>\n  <groupId>org.apache.camel</groupId>\n  <artifactId>camel-core-engine</artifactId>\n  <version>4.22.2</version>\n</dependency></dependencies></dependencyManagement></project>")
	module := BuildCamelIndex(root).Modules[0]
	if module.Version != "4.22.2" || module.Runtime != "quarkus" {
		t.Fatalf("module = %+v", module)
	}
	if strings.Join(module.Components, ",") != "timer" {
		t.Fatalf("components = %v (debug and the Maven plugin are not components)", module.Components)
	}
}

func TestCamelJavaConcatenatedDestinations(t *testing.T) {
	root := t.TempDir()
	writeCamelFile(t, root, "pom.xml", camelQuarkusPom)
	writeCamelFile(t, root, "src/main/java/SagaRoute.java", `import org.apache.camel.builder.RouteBuilder; class SagaRoute extends RouteBuilder {
 public void configure(){
 ToolExecutionResultMessage.from(request, "Tool " + request.name());
 from("direct:" + "saga").to("jms:queue:train?exchangePattern=InOut" +
 "&replyTo=train.reply" + "&requestTimeout=30000", "direct:done")
 .to("http://" + host + "/orders");
 }
 }`)
	routes := BuildCamelIndex(root).Routes
	if len(routes) != 1 || routes[0].From != "direct:saga" || len(routes[0].Steps) != 3 {
		t.Fatalf("routes: %+v", routes)
	}
	steps := routes[0].Steps
	if steps[0].URI != "jms:queue:train?exchangePattern=InOut&replyTo=train.reply&requestTimeout=30000" || steps[1].URI != "direct:done" || !steps[2].Dynamic {
		t.Fatalf("steps: %+v", steps)
	}
}
