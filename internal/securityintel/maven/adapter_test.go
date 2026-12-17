package maven

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/securityintel"
)

// sampleTree è l'output di `mvn dependency:tree` per un progetto con una
// transitività e una dipendenza di test.
const sampleTree = `[INFO] Scanning for projects...
[INFO] com.example:app:jar:1.0
[INFO] +- org.springframework:spring-web:jar:5.3.0:compile
[INFO] |  \- org.springframework:spring-core:jar:5.3.0:compile
[INFO] +- org.springframework:spring-web:jar:5.3.0:compile
[INFO] +- org.example:noscope:jar:2.0
[INFO] +- not a coordinate
[INFO] \- junit:junit:jar:4.12:test
[INFO]    \- org.hamcrest:hamcrest-core:jar:1.3:test
[WARNING] ignored line
[INFO] BUILD SUCCESS
`

// TestMain fa anche da finto Maven: con FAKE_MVN=tree stampa sampleTree, con
// FAKE_MVN=fail scrive un errore su stderr ed esce con 1, con FAKE_MVN=empty non
// stampa alcun albero.
func TestMain(m *testing.M) {
	switch os.Getenv("FAKE_MVN") {
	case "tree":
		_, _ = os.Stdout.WriteString(sampleTree)
		os.Exit(0)
	case "fail":
		_, _ = os.Stderr.WriteString("[ERROR] Non-resolvable parent POM\nmore detail\n")
		os.Exit(1)
	case "empty":
		_, _ = os.Stdout.WriteString("[INFO] BUILD SUCCESS\n")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func writeText(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func selfExecutable(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return self
}

func TestParseDependencyTreeBuildsPathsAndScopes(t *testing.T) {
	components, warnings := parseDependencyTree(sampleTree, "/work")
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v", warnings)
	}
	byName := map[string]securityintel.Component{}
	for _, component := range components {
		byName[component.Name] = component
	}
	if len(components) != 5 {
		t.Fatalf("components (duplicates dropped) = %+v", components)
	}
	web := byName["org.springframework:spring-web"]
	if !web.Direct || web.Origin != securityintel.OriginDeclared || web.Version != "5.3.0" || web.Exposure != securityintel.ExposureRuntime {
		t.Fatalf("spring-web = %+v", web)
	}
	core := byName["org.springframework:spring-core"]
	if core.Direct || core.Origin != securityintel.OriginTransitive {
		t.Fatalf("spring-core = %+v", core)
	}
	if path := strings.Join(core.DependencyPath, " > "); !strings.HasSuffix(path, "org.springframework:spring-web:jar:5.3.0:compile > org.springframework:spring-core") {
		t.Fatalf("spring-core path = %s", path)
	}
	if noScope := byName["org.example:noscope"]; noScope.Scope != securityintel.ScopeCompile {
		t.Fatalf("a missing scope means compile: %+v", noScope)
	}
	hamcrest := byName["org.hamcrest:hamcrest-core"]
	if hamcrest.Scope != securityintel.ScopeTest || hamcrest.Exposure != securityintel.ExposureTest || hamcrest.Direct {
		t.Fatalf("hamcrest = %+v", hamcrest)
	}
	if filepath.ToSlash(hamcrest.Manifest) != "/work/pom.xml" {
		t.Fatalf("manifest = %s", hamcrest.Manifest)
	}
	// Il primo spazio è quello dopo "[INFO]": non è un livello.
	for indent, want := range map[string]int{"": 0, " +- ": 1, " |  \\- ": 2, "    \\- ": 2, " |  |  +- ": 3} {
		if got := treeLevel(indent); got != want {
			t.Errorf("treeLevel(%q) = %d, want %d", indent, got, want)
		}
	}
}

func TestResolveWithFakeMaven(t *testing.T) {
	project := t.TempDir()
	pomPath := filepath.Join(project, "pom.xml")
	writeText(t, pomPath, `<project><modelVersion>4.0.0</modelVersion><groupId>app</groupId><artifactId>app</artifactId><version>1</version>
<dependencies>`+dep("x", "local", "1.0", "")+`</dependencies></project>`)
	self := selfExecutable(t)
	adapter := &Adapter{Resolver: Resolver{MavenExecutable: self, LocalRepository: t.TempDir()}}
	target := securityintel.Target{Manifest: pomPath}

	t.Setenv("FAKE_MVN", "tree")
	resolution, err := adapter.Resolve(context.Background(), target, securityintel.ResolveOptions{AllowProcesses: true, Environment: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolution.Components) != 5 {
		t.Fatalf("Maven tree must win over the local model: %+v", resolution.Components)
	}

	// Senza autorizzazione, con Maven in errore o senza albero si degrada al modello locale.
	for _, mode := range []string{"fail", "empty"} {
		t.Setenv("FAKE_MVN", mode)
		local, err := adapter.Resolve(context.Background(), target, securityintel.ResolveOptions{AllowProcesses: true})
		if err != nil || len(local.Components) != 1 || local.Components[0].Name != "x:local" {
			t.Fatalf("%s: fallback = %+v %v", mode, local.Components, err)
		}
	}
	local, err := adapter.Resolve(context.Background(), target, securityintel.ResolveOptions{})
	if err != nil || len(local.Components) != 1 {
		t.Fatalf("unauthorized fallback = %+v %v", local, err)
	}

	r := &Resolver{MavenExecutable: self}
	t.Setenv("FAKE_MVN", "fail")
	if _, err := r.resolveWithMaven(context.Background(), pomPath, securityintel.ResolveOptions{AllowProcesses: true}); err == nil || !strings.Contains(err.Error(), "Non-resolvable parent POM") || strings.Contains(err.Error(), "more detail") {
		t.Fatalf("Maven failure must report the first stderr line: %v", err)
	}
	t.Setenv("FAKE_MVN", "empty")
	if _, err := r.resolveWithMaven(context.Background(), pomPath, securityintel.ResolveOptions{AllowProcesses: true}); err == nil || !strings.Contains(err.Error(), "no dependency tree") {
		t.Fatalf("empty tree err = %v", err)
	}
	if _, err := r.resolveWithMaven(context.Background(), pomPath, securityintel.ResolveOptions{}); err == nil || !strings.Contains(err.Error(), "not authorized") {
		t.Fatalf("unauthorized err = %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if _, err := (&Resolver{}).resolveWithMaven(context.Background(), pomPath, securityintel.ResolveOptions{AllowProcesses: true}); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("missing Maven err = %v", err)
	}
	if _, err := (&Resolver{}).Resolve(context.Background(), filepath.Join(project, "missing.xml"), securityintel.ResolveOptions{}); err == nil {
		t.Fatal("missing pom must fail")
	}
}

func TestFindMavenPrefersTheProjectWrapper(t *testing.T) {
	directory := t.TempDir()
	wrapper := "mvnw"
	if filepath.Separator == '\\' {
		wrapper = "mvnw.cmd"
	}
	writeText(t, filepath.Join(directory, wrapper), "")
	t.Setenv("PATH", t.TempDir())
	if got := findMaven([]string{"MAVEN_WRAPPER_DIR=" + directory}); got != filepath.Join(directory, wrapper) {
		t.Fatalf("findMaven = %q", got)
	}
	if got := findMaven(nil); got != "" {
		t.Fatalf("no Maven on PATH = %q", got)
	}
	if env := processEnvironment([]string{"A=1"}); len(env) != 1 {
		t.Fatalf("explicit environment must be used as is: %v", env)
	}
	if len(processEnvironment(nil)) == 0 {
		t.Fatal("default environment must be inherited")
	}
	if firstLine("  \n", "fallback") != "fallback" || firstLine("one\ntwo", "") != "one" || firstLine("one", "") != "one" {
		t.Fatal("firstLine")
	}
}

func TestDiscoverFindsPOMsAndGradleBuilds(t *testing.T) {
	root := t.TempDir()
	writeText(t, filepath.Join(root, "service", "pom.xml"), `<project><artifactId>service</artifactId></project>`)
	writeText(t, filepath.Join(root, "service", "module", "pom.xml"), `<project><artifactId>module</artifactId></project>`)
	writeText(t, filepath.Join(root, "broken", "pom.xml"), `<project>`)
	writeText(t, filepath.Join(root, "service", "target", "pom.xml"), `<project/>`)
	writeText(t, filepath.Join(root, "android", "build.gradle.kts"), `dependencies { implementation("com.squareup.okhttp3:okhttp:4.9.0") }`)
	writeText(t, filepath.Join(root, "android", "build", "build.gradle"), ``)

	adapter := New()
	if adapter.Ecosystem() != securityintel.EcosystemMaven {
		t.Fatal("ecosystem")
	}
	targets, err := adapter.Discover(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, target := range targets {
		names = append(names, target.Name)
	}
	if strings.Join(names, ",") != "broken,service,android" {
		t.Fatalf("targets = %v", names)
	}
	resolution, err := adapter.Resolve(context.Background(), targets[2], securityintel.ResolveOptions{})
	if err != nil || len(resolution.Components) != 1 || resolution.Components[0].Name != "com.squareup.okhttp3:okhttp" {
		t.Fatalf("gradle resolution = %+v %v", resolution, err)
	}
	if _, err := adapter.Resolve(context.Background(), securityintel.Target{Manifest: filepath.Join(root, "missing", "pom.xml")}, securityintel.ResolveOptions{}); err == nil {
		t.Fatal("missing pom must fail")
	}
}

func TestResolveLocalParentPluginsAndWarnings(t *testing.T) {
	repository := t.TempDir()
	project := t.TempDir()
	// Il parent è nel progetto (relativePath) e gestisce le versioni; importa un BOM che manca.
	writeText(t, filepath.Join(project, "parent", "pom.xml"), `<project><modelVersion>4.0.0</modelVersion><groupId>app</groupId><artifactId>parent</artifactId><version>1</version>
<properties><lib.version>3.1</lib.version></properties>
<parent><groupId>org.missing</groupId><artifactId>grand</artifactId><version>9</version></parent>
<dependencyManagement><dependencies>`+
		dep("x", "managed", "${lib.version}", "<scope>runtime</scope>")+
		dep("x", "plugin-dep", "7", "")+
		dep("org.missing", "bom", "1", "<type>pom</type><scope>import</scope>")+
		`</dependencies></dependencyManagement></project>`)
	pomPath := filepath.Join(project, "app", "pom.xml")
	writeText(t, pomPath, `<project><modelVersion>4.0.0</modelVersion>
<parent><groupId>app</groupId><artifactId>parent</artifactId><version>1</version><relativePath>../parent</relativePath></parent>
<artifactId>app</artifactId>
<dependencies>`+
		dep("x", "managed", "", "")+
		dep("x", "declared", "1.0", "")+
		dep("x", "declared", "1.0", "")+
		dep("x", "optional", "1.0", "<optional>true</optional>")+
		dep("x", "unmanaged", "", "")+
		dep("", "nogroup", "1", "")+
		dep("x", "bom-ish", "1", "<scope>import</scope>")+
		`</dependencies>
<build><plugins><plugin><artifactId>p</artifactId><dependencies>`+
		dep("x", "plugin-dep", "", "")+
		dep("x", "plugin-unmanaged", "", "")+
		dep("", "plugin-nogroup", "1", "")+
		dep("x", "declared", "1.0", "")+
		`</dependencies></plugin></plugins></build></project>`)

	resolver := &Resolver{LocalRepository: repository}
	result, err := resolver.Resolve(context.Background(), pomPath, securityintel.ResolveOptions{IncludePluginDependencies: true})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]securityintel.Component{}
	for _, component := range result.Components {
		byName[component.Name] = component
	}
	if len(byName) != 3 || len(result.Components) != 3 {
		t.Fatalf("components = %+v", result.Components)
	}
	managed := byName["x:managed"]
	if managed.Version != "3.1" || managed.Origin != securityintel.OriginManaged || managed.Scope != securityintel.ScopeRuntime {
		t.Fatalf("managed = %+v", managed)
	}
	if plugin := byName["x:plugin-dep"]; plugin.Origin != securityintel.OriginPlugin || plugin.Exposure != securityintel.ExposureBuild || plugin.Version != "7" {
		t.Fatalf("plugin = %+v", plugin)
	}
	if declared := byName["x:declared"]; declared.DependencyPath[0] != "app" {
		t.Fatalf("declared = %+v", declared)
	}
	warnings := strings.Join(result.Warnings, "\n")
	for _, want := range []string{
		"x:unmanaged has no version",
		"has no groupId or artifactId",
		"BOM org.missing:bom",
		"parent POM org.missing:grand",
	} {
		if !strings.Contains(warnings, want) {
			t.Errorf("warnings miss %q:\n%s", want, warnings)
		}
	}

	withOptional, err := resolver.Resolve(context.Background(), pomPath, securityintel.ResolveOptions{IncludeOptional: true})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, component := range withOptional.Components {
		found = found || component.Name == "x:optional"
	}
	if !found {
		t.Fatal("optional dependencies must be included on request")
	}
}

func TestResolveLocalWithoutRepositoryWarnsAboutTransitives(t *testing.T) {
	project := t.TempDir()
	pomPath := filepath.Join(project, "pom.xml")
	writeText(t, pomPath, `<project><artifactId>solo</artifactId><dependencies>`+dep("x", "a", "1", "")+`</dependencies></project>`)
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	result, err := (&Resolver{}).resolveLocal(pomPath, securityintel.ResolveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Components) != 1 || result.Transitive {
		t.Fatalf("result = %+v", result)
	}
	if !strings.Contains(strings.Join(result.Warnings, "\n"), "transitive dependencies were not resolved") {
		t.Fatalf("warnings = %v", result.Warnings)
	}
	if rootName(POM{}) != "project" {
		t.Fatal("rootName fallback")
	}
}

func TestLocalRepositoryOptionsAndVerifySteps(t *testing.T) {
	if got := LocalRepository([]string{"maven.repo.local=/repo"}); got != "/repo" {
		t.Fatalf("explicit repository = %q", got)
	}
	if got := LocalRepository([]string{`MAVEN_OPTS=-Xmx1g -Dmaven.repo.local="/opts/repo" -Dx=y`}); got != "/opts/repo" {
		t.Fatalf("MAVEN_OPTS repository = %q", got)
	}
	if _, ok := extractOption("-Da=b", "-Dmissing="); ok {
		t.Fatal("missing option must not be found")
	}
	steps := New().VerifySteps(securityintel.Target{Root: "/work", Manifest: "/work/pom.xml"}, securityintel.Component{}, "2.0", securityintel.ResolveOptions{Offline: true})
	if len(steps) != 2 || steps[0].Command != "mvn -B -o compile" || steps[1].Args[len(steps[1].Args)-1] != "test" || !steps[0].RequiresProcess {
		t.Fatalf("offline steps = %+v", steps)
	}
	if online := New().VerifySteps(securityintel.Target{Manifest: "/work/pom.xml"}, securityintel.Component{}, "2.0", securityintel.ResolveOptions{}); online[0].Command != "mvn -B compile" {
		t.Fatalf("online command = %q", online[0].Command)
	}
	scopes := map[string]securityintel.Scope{
		"testImplementation":  securityintel.ScopeTest,
		"compileOnly":         securityintel.ScopeProvided,
		"providedCompile":     securityintel.ScopeProvided,
		"runtimeOnly":         securityintel.ScopeRuntime,
		"developmentOnly":     securityintel.ScopeRuntime,
		"annotationProcessor": securityintel.ScopeBuild,
		"kapt":                securityintel.ScopeBuild,
		"implementation":      securityintel.ScopeCompile,
	}
	for configuration, want := range scopes {
		if got := gradleScope(configuration); got != want {
			t.Errorf("gradleScope(%s) = %s, want %s", configuration, got, want)
		}
	}
}

// Il decoder deve saltare tableswitch, lookupswitch e wide per arrivare
// all'invocazione che li segue: un errore di allineamento perderebbe la conferma.
func TestBytecodeDecoderSkipsVariableLengthInstructions(t *testing.T) {
	builder := newClassBuilder()
	invoke := invokeStatic(builder.methodRef("org/apache/commons/text/StringEscapeUtils", "unescapeJava"))
	code := []byte{0xaa, 0, 0, 0}               // tableswitch + padding to 4
	code = append(code, 0, 0, 0, 0)             // default
	code = append(code, 0, 0, 0, 0, 0, 0, 0, 1) // low=0 high=1
	code = append(code, 0, 0, 0, 0, 0, 0, 0, 0) // two offsets
	code = append(code, 0xab, 0, 0, 0)          // lookupswitch at pc 24 + padding
	code = append(code, 0, 0, 0, 0, 0, 0, 0, 1) // default, npairs=1
	code = append(code, 0, 0, 0, 1, 0, 0, 0, 0) // one pair
	code = append(code, 0xc4, 0x15, 0, 1)       // wide iload
	code = append(code, 0xc4, 0x84, 0, 1, 0, 1) // wide iinc
	code = append(code, invoke...)
	code = append(code, returnInstruction...)
	root := t.TempDir()
	writeClass(t, root, "com/example/App", builder.build("com/example/App", code))
	finding := findingWithDetails("org.apache.commons.text.StringEscapeUtils.unescapeJava", "", testComponent)
	if evidence := analyze(t, root, finding); !evidence.Confirmed {
		t.Fatalf("the invocation after the switches must be confirmed: %+v", evidence)
	}
}

func TestBytecodeDecoderStopsOnMalformedInstructions(t *testing.T) {
	tests := map[string][]byte{
		"unknown opcode":        {0xcb},
		"truncated tableswitch": {0xaa, 0, 0, 0, 0, 0, 0, 0},
		"inverted tableswitch":  {0xaa, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2, 0, 0, 0, 1},
		"huge lookupswitch":     {0xab, 0, 0, 0, 0, 0, 0, 0, 0x7f, 0, 0, 0},
		"truncated wide":        {0xc4},
		"truncated wide iinc":   {0xc4, 0x84, 0},
		"truncated wide load":   {0xc4, 0x15},
	}
	for name, prefix := range tests {
		t.Run(name, func(t *testing.T) {
			builder := newClassBuilder()
			code := append(append([]byte{}, prefix...), invokeStatic(builder.methodRef("org/apache/commons/text/StringEscapeUtils", "unescapeJava"))...)
			if name == "truncated wide" || name == "truncated wide iinc" || name == "truncated wide load" {
				code = append([]byte{}, prefix...) // la troncatura è a fine codice
			}
			root := t.TempDir()
			writeClass(t, root, "com/example/App", builder.build("com/example/App", code))
			finding := findingWithDetails("org.apache.commons.text.StringEscapeUtils.unescapeJava", "", testComponent)
			if evidence := analyze(t, root, finding); evidence.Confirmed {
				t.Fatal("an invocation after an undecodable instruction must not be confirmed")
			}
		})
	}
}
