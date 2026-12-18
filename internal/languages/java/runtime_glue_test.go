package java

import (
	jsonv1 "encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/sdk"
)

// fakeDebugServer answers the JDT LS debug commands from a table; a missing command fails.
func fakeDebugServer(answers map[string]string, failing ...string) DebugCommand {
	return func(command string, _ ...any) (jsonv1.RawMessage, error) {
		if slices.Contains(failing, command) {
			return nil, errors.New(command + " failed")
		}
		answer, ok := answers[command]
		if !ok {
			return nil, errors.New("unexpected " + command)
		}
		return jsonv1.RawMessage(answer), nil
	}
}

func TestResolveDebugProject(t *testing.T) {
	mains := `[{"mainClass":"a.Other","projectName":"other"},{"mainClass":"a.App","projectName":"app"}]`
	options := &DebugOptions{MainClass: "a.App", ProjectName: "stale"}
	if err := ResolveDebugProject("file:///p", options, fakeDebugServer(map[string]string{CommandResolveMainClass: mains})); err != nil || options.ProjectName != "app" {
		t.Fatalf("project = %q, err = %v", options.ProjectName, err)
	}
	missing := &DebugOptions{MainClass: "a.Missing"}
	if err := ResolveDebugProject("file:///p", missing, fakeDebugServer(map[string]string{CommandResolveMainClass: mains})); err == nil || !strings.Contains(err.Error(), "a.Missing") {
		t.Fatalf("a class that is not a main must be rejected: %v", err)
	}
	if err := ResolveDebugProject("file:///p", missing, fakeDebugServer(map[string]string{CommandResolveMainClass: `{"x":1}`})); err == nil {
		t.Fatal("an unexpected answer must be rejected")
	}
	if err := ResolveDebugProject("file:///p", missing, fakeDebugServer(nil, CommandResolveMainClass)); err == nil {
		t.Fatal("a failing server must be reported")
	}
}

func TestPrepareDebugRuntime(t *testing.T) {
	answers := map[string]string{
		CommandBuildWorkspace:   "1",
		CommandResolveClasspath: `[["mod.jar"],["a.jar","b.jar"]]`,
		CommandResolveJavaExec:  `"/jdk/bin/java"`,
	}
	options := &DebugOptions{MainClass: "a.App", ProjectName: "app"}
	if err := PrepareDebugRuntime(options, fakeDebugServer(answers)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(options.ModulePaths, []string{"mod.jar"}) || !slices.Equal(options.ClassPaths, []string{"a.jar", "b.jar"}) || options.JavaExec != "/jdk/bin/java" {
		t.Fatalf("options = %+v", options)
	}

	cases := map[string]struct {
		answers map[string]string
		failing []string
		want    string
	}{
		"build fails to run":  {answers, []string{CommandBuildWorkspace}, "could not compile"},
		"no build result":     {map[string]string{CommandBuildWorkspace: `"x"`}, nil, "did not return a build result"},
		"cancelled":           {map[string]string{CommandBuildWorkspace: "3"}, nil, "cancelled"},
		"compilation failed":  {map[string]string{CommandBuildWorkspace: "2"}, nil, "compilation failed"},
		"classpath fails":     {answers, []string{CommandResolveClasspath}, "resolveClasspath failed"},
		"classpath malformed": {map[string]string{CommandBuildWorkspace: "1", CommandResolveClasspath: `[["a"]]`}, nil, "unexpected classpath"},
		"java exec fails":     {answers, []string{CommandResolveJavaExec}, "resolveJavaExecutable failed"},
	}
	for name, tc := range cases {
		err := PrepareDebugRuntime(&DebugOptions{MainClass: "a.App", ProjectName: "app"}, fakeDebugServer(tc.answers, tc.failing...))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

func TestResolveAttachProject(t *testing.T) {
	name, err := ResolveAttachProject("file:///p", fakeDebugServer(map[string]string{CommandResolveMainClass: `[{"projectName":""},{"projectName":"app"},{"projectName":"app"}]`}))
	if err != nil || name != "app" {
		t.Fatalf("name = %q err = %v", name, err)
	}
	if _, err := ResolveAttachProject("file:///p", fakeDebugServer(map[string]string{CommandResolveMainClass: `[{"projectName":"a"},{"projectName":"b"}]`})); err == nil {
		t.Fatal("two projects must ask for a narrower working directory")
	}
	if _, err := ResolveAttachProject("file:///p", fakeDebugServer(map[string]string{CommandResolveMainClass: `nope`})); err == nil {
		t.Fatal("a malformed answer must fail")
	}
	if _, err := ResolveAttachProject("file:///p", fakeDebugServer(nil, CommandResolveMainClass)); err == nil {
		t.Fatal("a failing server must fail")
	}
}

func TestLanguageIdentityAndImplementationMarkers(t *testing.T) {
	lang := New()
	if lang.ID() != ID || lang.Name() != "Java" {
		t.Fatalf("identity = %q %q", lang.ID(), lang.Name())
	}
	for kind, want := range map[int]string{5: language.MarkerImplementedBy, 6: language.MarkerImplementedBy, 11: language.MarkerImplementedBy, 12: ""} {
		if got := lang.ImplementationDirection(kind); got != want {
			t.Errorf("ImplementationDirection(%d) = %q, want %q", kind, got, want)
		}
	}
	if !slices.Equal(lang.RunKinds(), []string{KindMain, KindAttach, KindMaven, KindTomcat, KindWildFly}) {
		t.Fatalf("run kinds = %v", lang.RunKinds())
	}
}

func TestValidateRunConfiguration(t *testing.T) {
	lang := New()
	valid := map[string]string{
		KindMain:    `{"mainClass":"a.App"}`,
		KindTomcat:  `{"httpPort":"8081","contextPath":"/billing"}`,
		KindWildFly: `{"httpPort":"9090","config":"standalone-full.xml"}`,
		KindAttach:  `{"host":"127.0.0.1","port":"5005"}`,
		KindMaven:   `anything`,
	}
	for kind, options := range valid {
		if err := lang.ValidateRunConfiguration(run.Configuration{Kind: run.Kind(kind), LanguageOptions: []byte(options)}); err != nil {
			t.Errorf("%s %s: %v", kind, options, err)
		}
	}
	invalid := []struct{ kind, options string }{
		{KindMain, `{`},
		{KindMain, `{"mainClass":""}`},
		{KindTomcat, `{`},
		{KindTomcat, `{"httpPort":"0"}`},
		{KindTomcat, `{"contextPath":"/a b"}`},
		{KindWildFly, `{`},
		{KindWildFly, `{"httpPort":"70000"}`},
		{KindWildFly, `{"config":"domain.xml"}`},
		{KindAttach, `{`},
		{KindAttach, `{"port":"0"}`},
		{KindAttach, `{"port":"x"}`},
		{KindAttach, `{"host":"a\nb","port":"5005"}`},
	}
	for _, tc := range invalid {
		if err := lang.ValidateRunConfiguration(run.Configuration{Kind: run.Kind(tc.kind), LanguageOptions: []byte(tc.options)}); err == nil {
			t.Errorf("%s %s must be rejected", tc.kind, tc.options)
		}
	}
}

func TestRunSchemaDescribesEveryKind(t *testing.T) {
	lang := New()
	required := map[string]string{KindMain: "mainClass", KindTomcat: "catalinaHome", KindWildFly: "jbossHome", KindAttach: "port"}
	for kind, key := range required {
		schema := lang.RunSchema(kind)
		if schema.Language != ID || schema.Kind != kind || !slices.ContainsFunc(schema.Fields, func(field run.Field) bool { return field.Key == key }) {
			t.Errorf("%s schema = %+v", kind, schema)
		}
	}
	if fields := lang.RunSchema("other").Fields; len(fields) != 0 {
		t.Fatalf("unknown kind fields = %+v", fields)
	}
}

func TestCommandSpecRejectsWhatCannotRun(t *testing.T) {
	lang := New()
	if _, err := lang.CommandSpec(run.Request{Kind: KindAttach}); err == nil || !strings.Contains(err.Error(), "Debug") {
		t.Fatalf("attach must ask for Debug: %v", err)
	}
	if _, err := lang.CommandSpec(run.Request{Kind: KindMain, LanguageOptions: []byte(`{`)}); err == nil {
		t.Fatal("malformed main options must fail")
	}
	if _, err := lang.CommandSpec(run.Request{Kind: KindTomcat, LanguageOptions: []byte(`{`)}); err == nil {
		t.Fatal("malformed Tomcat options must fail")
	}
	if _, err := ServerCommand("jetty", t.TempDir(), nil, 0, nil); err == nil {
		t.Fatal("an unknown server kind must fail")
	}
	if _, err := ServerCommand(KindWildFly, t.TempDir(), []byte(`{`), 0, nil); err == nil {
		t.Fatal("malformed WildFly options must fail")
	}
}

func TestDefaultContextName(t *testing.T) {
	cases := map[string]struct {
		pom  string
		want string
	}{
		"final name":  {`<project><artifactId>shop</artifactId><build><finalName>store</finalName></build></project>`, "store"},
		"placeholder": {`<project><artifactId>shop</artifactId><build><finalName>${x}</finalName></build></project>`, "shop"},
		"no artifact": {`<project></project>`, ""},
		"no pom":      {"", ""},
	}
	for name, tc := range cases {
		module := filepath.Join(t.TempDir(), "my app")
		if err := os.MkdirAll(module, 0o755); err != nil {
			t.Fatal(err)
		}
		if tc.pom != "" {
			if err := os.WriteFile(filepath.Join(module, "pom.xml"), []byte(tc.pom), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want := tc.want
		if want == "" {
			want = "my-app"
		}
		if got := defaultContextName(module); got != want {
			t.Errorf("%s: defaultContextName = %q, want %q", name, got, want)
		}
	}
}

func TestToolInstallPlansArePinnedAndRefuseAMissingToolsFolder(t *testing.T) {
	tools := t.TempDir()
	if _, err := CamelDebuggerInstallPlan(""); err == nil {
		t.Fatal("the Camel debugger plan needs a tools folder")
	}
	plan, err := CamelDebuggerInstallPlan(tools)
	if err != nil || !strings.Contains(plan.Command, camelDAPVersion) || plan.Directory != filepath.Dir(CamelDebuggerJar(tools)) {
		t.Fatalf("plan = %+v err = %v", plan, err)
	}
	if err := plan.Prepare(); err != nil || !isDirectory(plan.Directory) {
		t.Fatalf("prepare: %v", err)
	}

	if _, err := CamelCatalogInstallPlan("", "4.4.0"); err == nil {
		t.Fatal("the catalog plan needs a tools folder")
	}
	if _, err := CamelCatalogInstallPlan(tools, "latest"); err == nil {
		t.Fatal("an unresolved Camel version must be refused")
	}
	catalog, err := CamelCatalogInstallPlan(tools, "4.4.0")
	if err != nil || !strings.Contains(catalog.Command, "camel-catalog-4.4.0.jar") {
		t.Fatalf("catalog = %+v err = %v", catalog, err)
	}
	if err := catalog.Prepare(); err != nil {
		t.Fatal(err)
	}

	if _, err := DecompilerInstallPlan(""); err == nil {
		t.Fatal("the decompiler plan needs a tools folder")
	}
	decompiler, err := DecompilerInstallPlan(tools)
	if err != nil || filepath.Dir(DecompilerJar(tools)) != decompiler.Directory {
		t.Fatalf("decompiler = %+v err = %v", decompiler, err)
	}
	if err := decompiler.Prepare(); err != nil {
		t.Fatal(err)
	}
	if got := DecompiledLibraryDirectory("cache", "g", "a", "1"); got != filepath.Join("cache", libraryDecompiled, "g", "a", "1") {
		t.Fatalf("library directory = %q", got)
	}
}

func TestDecompileJobAbortRemovesTheStaging(t *testing.T) {
	staging := filepath.Join(t.TempDir(), "staging")
	if err := os.MkdirAll(filepath.Join(staging, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (DecompileJob{Staging: staging}).Abort(); err != nil || isDirectory(staging) {
		t.Fatalf("abort: %v", err)
	}
}

func TestCamelDebugJavaPicksAModernEnoughJDK(t *testing.T) {
	modern := fakeJDK(t, "21.0.2")
	got, err := CamelDebugJava(modern)
	if err != nil || got != filepath.Join(modern, "bin", sdk.ExecutableName("java")) {
		t.Fatalf("java = %q err = %v", got, err)
	}
	if javaBinaryIn(modern) != got {
		t.Fatalf("javaBinaryIn = %q", javaBinaryIn(modern))
	}
}

func TestCamelDebugSetupChange(t *testing.T) {
	root := writeFixture(t, map[string]string{
		"app/pom.xml": "<project>\n  <dependencies>\n    <dependency><artifactId>camel-core</artifactId></dependency>\n  </dependencies>\n</project>\n",
	})
	module := CamelDebugModule{Root: "app", BuildFile: "app/pom.xml", Runtime: "main", Missing: []CamelDebugDependency{{GroupID: "org.apache.camel", ArtifactID: "camel-debug", Version: "4.4.0"}}}
	change, err := CamelDebugSetupChange(root, module)
	if err != nil || len(change.Files) != 1 {
		t.Fatalf("change = %+v err = %v", change, err)
	}
	file := change.Files[0]
	if !strings.Contains(file.NewContent, "<artifactId>camel-debug</artifactId>") || file.RelativePath != "app/pom.xml" || len(file.Edits) != 1 {
		t.Fatalf("file change = %+v", file)
	}
	if empty, err := CamelDebugSetupChange(root, CamelDebugModule{BuildFile: "app/pom.xml"}); err != nil || len(empty.Files) != 0 {
		t.Fatalf("nothing missing: %+v %v", empty, err)
	}
	if _, err := CamelDebugSetupChange(root, CamelDebugModule{BuildFile: "missing/pom.xml", Missing: module.Missing}); err == nil {
		t.Fatal("a missing build file must fail")
	}
	noDeps := writeFixture(t, map[string]string{"pom.xml": "<project/>"})
	if _, err := CamelDebugSetupChange(noDeps, CamelDebugModule{BuildFile: "pom.xml", Missing: module.Missing}); err == nil {
		t.Fatal("a pom without dependencies must ask for a manual edit")
	}
}

func TestBuildArgumentHelpers(t *testing.T) {
	if got := DependencyTreeArguments("out.txt"); !slices.Contains(got, "-DoutputFile=out.txt") || !slices.Contains(got, DependencyTreePlugin+":tree") {
		t.Fatalf("tree arguments = %q", got)
	}
	if got := GradleLibrariesArguments("init.gradle"); got[len(got)-1] != "adomniaLibraries" || !slices.Contains(got, "init.gradle") {
		t.Fatalf("libraries arguments = %q", got)
	}
	if got := GradleSourcesArguments("init.gradle", "g", "a", "1"); got[len(got)-1] != "-Padomnia.coordinate=g:a:1" {
		t.Fatalf("sources arguments = %q", got)
	}
	if got := SourcesDownloadArguments("g", "a", "1"); !slices.Contains(got, "-Dartifact=g:a:1:jar:sources") {
		t.Fatalf("download arguments = %q", got)
	}
	if got := (Library{GroupID: "g", ArtifactID: "a", Version: "1"}).Coordinate(); got != "g:a:1" {
		t.Fatalf("coordinate = %q", got)
	}
	if _, err := TestDebugArguments(UnitMaven, "src/test/java/a/AppTest.java", "bad name"); err == nil {
		t.Fatal("an invalid method must be rejected")
	}
	arguments, err := TestDebugArguments(UnitMaven, "src/test/java/a/AppTest.java", "works")
	if err != nil || !strings.Contains(strings.Join(arguments, " "), "AppTest") {
		t.Fatalf("test debug arguments = %q err = %v", arguments, err)
	}
}

func TestBuildToolOf(t *testing.T) {
	if _, _, _, err := BuildToolOf(t.TempDir()); err == nil {
		t.Fatal("a folder without a build file must fail")
	}
	module := writeFixture(t, map[string]string{"pom.xml": "<project/>", "mvnw": "", "mvnw.cmd": "", ".mvn/wrapper/maven-wrapper.properties": "distributionUrl=x"})
	executable, label, kind, err := BuildToolOf(module)
	if err != nil || kind != UnitMaven || executable == "" || label == "" {
		t.Fatalf("tool = %q %q %q err = %v", executable, label, kind, err)
	}
}

func TestGradleAndCoverageInitScriptsAreWrittenOnce(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	t.Setenv("LocalAppData", cache)
	t.Setenv("HOME", cache)
	for name, write := range map[string]func() (string, error){"main": gradleInitScript, "jacoco": jacocoInitScript} {
		first, err := write()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		second, err := write()
		if err != nil || first != second {
			t.Fatalf("%s: second write %q %v", name, second, err)
		}
		if data, err := os.ReadFile(first); err != nil || len(data) == 0 {
			t.Fatalf("%s: script not written: %v", name, err)
		}
	}
}

func TestReadJaCoCoReportsSkipsUnreadableReports(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.xml")
	bad := filepath.Join(dir, "bad.xml")
	if err := os.WriteFile(good, []byte(sampleJaCoCo), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("<report"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := ReadJaCoCoReports([]string{good, bad, filepath.Join(dir, "missing.xml")})
	if len(files) != 1 {
		t.Fatalf("files = %+v", files)
	}
}

func TestEclipseVariablePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ADOMNIA_TEST_TOMCAT_HOME", home)
	if got := eclipseVariablePath("ADOMNIA_TEST_TOMCAT_HOME/lib/servlet-api.jar"); got != filepath.Join(home, "lib", "servlet-api.jar") {
		t.Fatalf("path = %q", got)
	}
	if got := eclipseVariablePath("ADOMNIA_TEST_UNSET_VARIABLE/x.jar"); got != "" {
		t.Fatalf("unset variable = %q", got)
	}
}

func TestReadPomDependenciesFromDisk(t *testing.T) {
	root := writeFixture(t, map[string]string{"pom.xml": `<project><dependencies><dependency><groupId>g</groupId><artifactId>a</artifactId><version>1.0</version></dependency></dependencies></project>`})
	deps, err := ReadPomDependencies(filepath.Join(root, "pom.xml"))
	if err != nil || len(deps) != 1 || deps[0].Key() != "g:a" {
		t.Fatalf("deps = %+v err = %v", deps, err)
	}
	if _, err := ReadPomDependencies(filepath.Join(root, "missing.xml")); err == nil {
		t.Fatal("a missing pom must fail")
	}
}

func TestEndpointRequestShapeReadsEveryParameterKind(t *testing.T) {
	source := []byte(`package com.acme;

@RestController
@RequestMapping("/orders")
public class OrderController {
    @PostMapping("/{id}")
    public Order update(@PathVariable("id") String id, @RequestParam(value = "dry", required = false, defaultValue = "no") boolean dry,
        @RequestHeader("X-Trace") String trace, @CookieValue(name = "session") String session, @RequestBody List<Order> orders) {
        return null;
    }
}

@Path("/legacy")
public class LegacyResource {
    @POST
    @Path("/{code}")
    public Response create(@PathParam("code") String code, @QueryParam("q") String q, @HeaderParam("H") String h,
        @CookieParam("c") String c, @FormParam("f") String f, @BeanParam Filter filter, @Context UriInfo info, Set<Order> body) {
        return null;
    }
}
`)
	endpoints := EndpointsInFile("Orders.java", source)
	byClass := map[string]SpringEndpoint{}
	for _, endpoint := range endpoints {
		byClass[endpoint.Class] = endpoint
	}
	spring := byClass["com.acme.OrderController"]
	if spring.BodyType != "Order" || !spring.BodyArray {
		t.Fatalf("spring endpoint = %+v", spring)
	}
	in := map[string]SpringParam{}
	for _, param := range spring.Params {
		in[param.In+":"+param.Name] = param
	}
	if dry := in["query:dry"]; dry.Required || dry.Default != "no" {
		t.Fatalf("query param = %+v (all %+v)", dry, spring.Params)
	}
	for _, key := range []string{"path:id", "header:X-Trace", "cookie:session"} {
		if _, ok := in[key]; !ok {
			t.Errorf("missing %s in %+v", key, spring.Params)
		}
	}
	jaxrs := byClass["com.acme.LegacyResource"]
	kinds := map[string]bool{}
	for _, param := range jaxrs.Params {
		kinds[param.In] = true
	}
	for _, kind := range []string{"path", "query", "header", "cookie", "form"} {
		if !kinds[kind] {
			t.Errorf("JAX-RS %s param missing: %+v", kind, jaxrs.Params)
		}
	}
	if jaxrs.BodyType != "Order" || !jaxrs.BodyArray {
		t.Fatalf("JAX-RS body = %q %v", jaxrs.BodyType, jaxrs.BodyArray)
	}
	if isJaxRsContextType("Order") || !isJaxRsContextType("UriInfo") {
		t.Fatal("context types misclassified")
	}
}
