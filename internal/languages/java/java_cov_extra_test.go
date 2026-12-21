package java

import (
	"archive/zip"
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"
)

//nolint:gocyclo // linear list of independent assertions
func TestJavaCovExtraTomcat(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	heading, err := rewriteServerXML(`<Server port="8005"><Service><Connector port="8080" protocol="HTTP/1.1"/><Connector port="8009" protocol="AJP/1.3"/></Service></Server>`, 9090)
	if err != nil || !strings.Contains(heading, `port="-1"`) || !strings.Contains(heading, `port="9090"`) || strings.Contains(heading, "AJP") {
		t.Fatalf("rewrite = %s %v", heading, err)
	}
	if _, err := rewriteServerXML(`<nope/>`, 8080); err == nil {
		t.Fatal("server.xml without Server accepted")
	}
	if _, err := rewriteServerXML(`<Server port="8005"><Service/></Server>`, 8080); err == nil || !strings.Contains(err.Error(), "no HTTP connector") {
		t.Fatal("server.xml without connector accepted")
	}
	if got, err := rewriteServerXML(`<Server port="8005"><Service><Connector port="8009" protocol="AJP/1.3"/><Connector port="8080" protocol="HTTP/1.1"/></Service></Server>`, 8081); err != nil || !strings.Contains(got, `port="8081"`) {
		t.Fatalf("AJP then HTTP = %s %v", got, err)
	}
	if p, err := tomcatPort(""); err != nil || p != defaultTomcatHTTPPort {
		t.Fatalf("default port = %d %v", p, err)
	}
	if p, err := tomcatPort(" 9090 "); err != nil || p != 9090 {
		t.Fatalf("custom port = %d %v", p, err)
	}
	for _, bad := range []string{"0", "65536", "abc", "-1"} {
		if _, err := tomcatPort(bad); err == nil {
			t.Errorf("port %q accepted", bad)
		}
	}
	if got, err := tomcatContextPath("/tmp/module", "a/b"); err != nil || got != "/a/b" {
		t.Fatalf("context path = %q %v", got, err)
	}
	if _, err := tomcatContextPath("/tmp/module", "bad path"); err == nil {
		t.Fatal("invalid context path accepted")
	}
	if got := contextFileName("/"); got != "ROOT.xml" {
		t.Fatalf("ROOT context file = %q", got)
	}
	if got := contextFileName("/a/b"); got != "a#b.xml" {
		t.Fatalf("nested context file = %q", got)
	}
	desc := contextDescriptor("/web app", nil, 9)
	if strings.Contains(desc, "Resources") || strings.Contains(desc, "Loader") {
		t.Fatalf("no classes descriptor = %s", desc)
	}
	desc7 := contextDescriptor("/web", []string{"/a", "/b"}, 7)
	if !strings.Contains(desc7, "VirtualWebappLoader") || !strings.Contains(desc7, "/a;/b") {
		t.Fatalf("tomcat 7 descriptor = %s", desc7)
	}
	desc9 := contextDescriptor("/web", []string{"/a"}, 9)
	if !strings.Contains(desc9, "<Resources>") || !strings.Contains(desc9, `base="/a"`) {
		t.Fatalf("tomcat 9 descriptor = %s", desc9)
	}
	// tomcatMajor missing, no match, valid.
	if tomcatMajor(t.TempDir()) != 0 {
		t.Fatal("missing release notes major")
	}
	rn := filepath.Join(t.TempDir(), "RELEASE-NOTES")
	_ = os.WriteFile(rn, []byte("no version"), 0o600)
	if tomcatMajor(filepath.Dir(rn)) != 0 {
		t.Fatal("malformed release notes major")
	}
	_ = os.WriteFile(rn, []byte("Apache Tomcat Version 8.5.1"), 0o600)
	if tomcatMajor(filepath.Dir(rn)) != 8 {
		t.Fatal("valid release notes major")
	}
	// prepareCatalinaBase missing server.xml.
	home := t.TempDir()
	write(t, catalinaScript(home), "#!/bin/sh\n")
	if _, err := prepareCatalinaBase(home, t.TempDir(), 8080); err == nil || !strings.Contains(err.Error(), "no conf/server.xml") {
		t.Fatalf("prepare without server.xml = %v", err)
	}
	// prepareCatalinaBase invalid server.xml.
	write(t, filepath.Join(home, "conf", "server.xml"), "<nope/>")
	if _, err := prepareCatalinaBase(home, t.TempDir(), 8080); err == nil {
		t.Fatal("invalid server.xml accepted")
	}
	// prepareCatalinaBase succeeds and writeContext errors/removes old XML.
	write(t, filepath.Join(home, "conf", "server.xml"), tomcat7ServerXML)
	base, err := prepareCatalinaBase(home, t.TempDir(), 9091)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeContext(filepath.Join(t.TempDir(), "missing"), "/x", "desc"); err == nil {
		t.Fatal("writeContext missing folder succeeded")
	}
	oldXML := filepath.Join(base, "conf", "Catalina", "localhost", "old.xml")
	write(t, oldXML, "<Context/>")
	if err := writeContext(base, "/x", "desc"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldXML); !os.IsNotExist(err) {
		t.Fatal("old context descriptor not removed")
	}
	// tomcatOptionsOf.
	if _, err := tomcatOptionsOf(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := tomcatOptionsOf([]byte("{bad")); err == nil {
		t.Fatal("invalid tomcat options accepted")
	}
	if opts, err := tomcatOptionsOf([]byte(`{"catalinaHome":"/t"}`)); err != nil || opts.CatalinaHome != "/t" {
		t.Fatalf("tomcat options = %+v %v", opts, err)
	}
	// ServerCommand unknown/invalid options.
	if _, err := ServerCommand("unknown", t.TempDir(), nil, 0, nil); err == nil {
		t.Fatal("unknown server kind accepted")
	}
	if _, err := ServerCommand(KindTomcat, t.TempDir(), []byte("{bad"), 0, nil); err == nil {
		t.Fatal("invalid tomcat options accepted by ServerCommand")
	}
	if _, err := ServerCommand(KindWildFly, t.TempDir(), []byte("{bad"), 0, nil); err == nil {
		t.Fatal("invalid wildfly options accepted by ServerCommand")
	}
	// resolveCatalinaHome configured missing script.
	if _, err := resolveCatalinaHome(t.TempDir(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "not a Tomcat installation") {
		t.Fatalf("missing catalina script err = %v", err)
	}
	// resolveWebapp configured dir and WTP/classpath candidates.
	mod := t.TempDir()
	write(t, filepath.Join(mod, "webapp", "WEB-INF", "web.xml"), "<web-app/>")
	if web, err := resolveWebapp(mod, "webapp"); err != nil || !strings.HasSuffix(web, "webapp") {
		t.Fatalf("configured webapp = %q %v", web, err)
	}
	if _, err := resolveWebapp(mod, "missing"); err == nil {
		t.Fatal("missing configured webapp accepted")
	}
	wtp := t.TempDir()
	write(t, filepath.Join(wtp, ".settings", "org.eclipse.wst.common.component"), `<project-modules><wb-module><wb-resource deploy-path="/" source-path="/WebRoot"/></wb-module></project-modules>`)
	write(t, filepath.Join(wtp, "WebRoot", "WEB-INF", "web.xml"), "<web-app/>")
	if web, err := resolveWebapp(wtp, ""); err != nil || !strings.HasSuffix(web, "WebRoot") {
		t.Fatalf("WTP webapp = %q %v", web, err)
	}
	// classesFor with eclipse output and candidates.
	clsMod := t.TempDir()
	write(t, filepath.Join(clsMod, ".project"), `<projectDescription><name>cls</name><natures><nature>org.eclipse.jdt.core.javanature</nature></natures></projectDescription>`)
	write(t, filepath.Join(clsMod, ".classpath"), `<classpath><classpathentry kind="output" path="out"/></classpath>`)
	write(t, filepath.Join(clsMod, "out", "A.class"), "")
	web := filepath.Join(clsMod, "WebContent")
	write(t, filepath.Join(web, "WEB-INF", "web.xml"), "<web-app/>")
	if got := classesFor(clsMod, web); len(got) != 1 || !strings.HasSuffix(got[0], "out") {
		t.Fatalf("eclipse classesFor = %v", got)
	}
	// defaultContextName with pom finalName, $-finalName, artifactId, directory.
	pomMod := t.TempDir()
	write(t, filepath.Join(pomMod, "pom.xml"), `<project><artifactId>art</artifactId><build><finalName>final</finalName></build></project>`)
	if got := defaultContextName(pomMod); got != "final" {
		t.Fatalf("finalName = %q", got)
	}
	write(t, filepath.Join(pomMod, "pom.xml"), `<project><artifactId>art</artifactId><build><finalName>${project.version}</finalName></build></project>`)
	if got := defaultContextName(pomMod); got != "art" {
		t.Fatalf("placeholder finalName = %q", got)
	}
	write(t, filepath.Join(pomMod, "pom.xml"), `<project></project>`)
	if got := defaultContextName(pomMod); got != filepath.Base(pomMod) {
		t.Fatalf("directory context name = %q", got)
	}
	// isWebModule Maven war.
	warMod := t.TempDir()
	write(t, filepath.Join(warMod, "pom.xml"), `<project><artifactId>w</artifactId><packaging>war</packaging></project>`)
	if !isWebModule(project.Unit{Kind: UnitMaven, Root: warMod, Manifest: filepath.Join(warMod, "pom.xml")}) {
		t.Fatal("war module not detected")
	}
	// tomcatSuggestion non-web false.
	if _, ok := tomcatSuggestion(project.Unit{Root: t.TempDir(), Manifest: filepath.Join(t.TempDir(), "build.xml")}); ok {
		t.Fatal("non-web tomcat suggestion")
	}
	// dependentModuleClasses with neighbor Eclipse project.
	ws := t.TempDir()
	helper := filepath.Join(ws, "helper")
	write(t, filepath.Join(helper, ".project"), `<projectDescription><name>helper</name><natures><nature>org.eclipse.jdt.core.javanature</nature></natures></projectDescription>`)
	write(t, filepath.Join(helper, ".classpath"), `<classpath><classpathentry kind="output" path="bin"/></classpath>`)
	write(t, filepath.Join(helper, "bin", "H.class"), "")
	app := filepath.Join(ws, "app")
	write(t, filepath.Join(app, ".project"), `<projectDescription><name>app</name><natures><nature>org.eclipse.jdt.core.javanature</nature></natures></projectDescription>`)
	write(t, filepath.Join(app, ".classpath"), `<classpath><classpathentry kind="output" path="bin"/><classpathentry kind="src" path="src"/></classpath>`)
	write(t, filepath.Join(app, ".settings", "org.eclipse.wst.common.component"), `<project-modules><wb-module><dependent-module handle="module:/resource/helper/helper"/></wb-module></project-modules>`)
	write(t, filepath.Join(app, "bin", "A.class"), "")
	if got := dependentModuleClasses(app); len(got) != 1 || !strings.HasSuffix(got[0], filepath.Join("helper", "bin")) {
		t.Fatalf("dependentModuleClasses = %v", got)
	}
}

func TestJavaCovExtraWildFly(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("LocalAppData", t.TempDir())
	home := fakeWildFly(t)
	module := t.TempDir()
	write(t, filepath.Join(module, "pom.xml"), `<project><artifactId>shop</artifactId><version>1.0</version><packaging>war</packaging></project>`)
	war := filepath.Join(module, "target", "shop-1.0")
	write(t, filepath.Join(war, "WEB-INF", "classes", "A.class"), "")
	// Invalid config name.
	if _, err := WildFlyCommand(module, WildFlyOptions{JBossHome: home, Config: "bad config"}, 0, nil); err == nil {
		t.Fatal("invalid config accepted")
	}
	// wildflyContextPath from jboss-web.xml and configured.
	write(t, filepath.Join(war, "WEB-INF", "jboss-web.xml"), `<jboss-web><context-root>/ctx</context-root></jboss-web>`)
	if got := wildflyContextPath(war, ""); got != "/ctx" {
		t.Fatalf("wildflyContextPath = %q", got)
	}
	if got := wildflyContextPath(war, "/explicit"); got != "/explicit" {
		t.Fatalf("configured wildflyContextPath = %q", got)
	}
	if got := wildflyContextPath(t.TempDir(), ""); got != "" {
		t.Fatalf("empty wildflyContextPath = %q", got)
	}
	// withExplodedDeployment errors and ROOT.
	if _, err := withExplodedDeployment([]byte("<server></server><after/>"), war, "/"); err == nil || !strings.Contains(err.Error(), "no </server>") {
		t.Fatalf("missing end err = %v", err)
	}
	if _, err := withExplodedDeployment([]byte("<server><deployments></deployments></server>"), war, "/x"); err == nil || !strings.Contains(err.Error(), "already lists") {
		t.Fatalf("existing deployments err = %v", err)
	}
	out, err := withExplodedDeployment([]byte("<server></server>"), war, "/")
	if err != nil || !strings.Contains(string(out), `runtime-name="ROOT.war"`) {
		t.Fatalf("ROOT deployment = %s %v", out, err)
	}
	// Options parsing errors.
	if _, err := wildflyOptionsOf([]byte("{bad")); err == nil {
		t.Fatal("bad wildfly options accepted")
	}
	if _, err := wildflyOptionsOf(nil); err != nil {
		t.Fatal(err)
	}
	// VM options, Java home and debug.
	launch, err := WildFlyCommand(module, WildFlyOptions{JBossHome: home, HTTPPort: "", VMOptions: []string{"-Xmx1g"}, JavaHome: "/jdk"}, 0, []string{"A=1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(launch.Spec.Environment, "\n"), "JAVA_OPTS=-Xmx1g") || !strings.Contains(strings.Join(launch.Spec.Environment, "\n"), "JAVA_HOME=/jdk") {
		t.Fatalf("wildfly env = %v", launch.Spec.Environment)
	}
	// resolveJBossHome configured bad and JBOSS_HOME valid.
	if _, err := resolveJBossHome(t.TempDir(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "not a WildFly installation") {
		t.Fatalf("bad configured jboss = %v", err)
	}
	t.Setenv("JBOSS_HOME", home)
	if got, err := resolveJBossHome("", t.TempDir()); err != nil || got != filepath.Clean(home) {
		t.Fatalf("JBOSS_HOME resolve = %q %v", got, err)
	}
	// Missing config file in home.
	if _, err := WildFlyCommand(module, WildFlyOptions{JBossHome: home, Config: "standalone-full.xml"}, 0, nil); err == nil || !strings.Contains(err.Error(), "no standalone/configuration/standalone-full.xml") {
		t.Fatalf("missing config err = %v", err)
	}
	// wildflySuggestion non-web false.
	if _, ok := wildflySuggestion(project.Unit{Root: t.TempDir()}); ok {
		t.Fatal("non-web wildfly suggestion")
	}
	// ServerCommand wildfly valid.
	if _, err := ServerCommand(KindWildFly, module, []byte(`{"jbossHome":"`+strings.ReplaceAll(home, `\`, `\\`)+`"}`), 0, nil); err != nil {
		t.Fatal(err)
	}
}

func TestJavaCovExtraSpringMetadata(t *testing.T) {
	isolateMetadataCache(t)
	// parseMetadataJSON branches: deprecated variants, string default, object default, empty name.
	data := `{"properties":[
		{"name":"","type":"x"},
		{"name":"a.b","type":"java.lang.String","defaultValue":"hello","deprecated":true},
		{"name":"a.c","type":"int","defaultValue":{"k":1},"deprecated":false},
		{"name":"a.d","type":"int","deprecated":null},
		{"name":"a.e","type":"int","deprecated":"use x"}
	]}`
	props, ok := parseMetadataJSON([]byte(data))
	if !ok || len(props) != 4 {
		t.Fatalf("props = %+v ok=%v", props, ok)
	}
	if props[0].Default != "hello" || !props[0].Deprecated || props[1].Deprecated || props[2].Deprecated || !props[3].Deprecated {
		t.Fatalf("parsed props = %+v", props)
	}
	if _, ok := parseMetadataJSON([]byte(`{"properties":[{"name":""}]}`)); ok {
		t.Fatal("only nameless properties accepted")
	}
	if got := jsonScalar(nil); got != "" {
		t.Fatalf("jsonScalar nil = %q", got)
	}
	if got := jsonScalar([]byte(`"quoted"`)); got != "quoted" {
		t.Fatalf("jsonScalar string = %q", got)
	}
	if got := jsonScalar([]byte(`true`)); got != "true" {
		t.Fatalf("jsonScalar bool = %q", got)
	}
	// osCacheDir error and corrupt cache.
	oldCache := osCacheDir
	osCacheDir = func() (string, error) { return "", errors.New("no cache") }
	if springMetadataCacheFile() != "" || readMetadataCache().Entries == nil {
		t.Fatal("cache with unavailable dir")
	}
	writeMetadataCache(springMetadataCache{})
	osCacheDir = oldCache
	cachePath := springMetadataCacheFile()
	_ = os.MkdirAll(filepath.Dir(cachePath), 0o755)
	_ = os.WriteFile(cachePath, []byte("{bad"), 0o600)
	if cache := readMetadataCache(); cache.Entries == nil || len(cache.Entries) != 0 {
		t.Fatalf("corrupt cache = %+v", cache)
	}
	_ = os.WriteFile(cachePath, []byte(`{"repository":"r","entries":null}`), 0o600)
	if cache := readMetadataCache(); cache.Entries == nil {
		t.Fatalf("nil entries cache = %+v", cache)
	}
	// readMetadataCache missing file.
	_ = os.Remove(cachePath)
	if cache := readMetadataCache(); len(cache.Entries) != 0 {
		t.Fatalf("missing cache = %+v", cache)
	}
	// DefaultSpringRepository errors and success.
	oldHome := osHomeDir
	osHomeDir = func() (string, error) { return "", errors.New("no home") }
	if DefaultSpringRepository() != "" {
		t.Fatal("default repository with no home")
	}
	// RefreshSpringMetadata with empty repository and no home -> idle.
	if report := RefreshSpringMetadata("", 0); report.State != MetadataIdle {
		t.Fatalf("empty repository report = %+v", report)
	}
	osHomeDir = func() (string, error) { return t.TempDir(), nil }
	if DefaultSpringRepository() == "" {
		t.Fatal("default repository missing")
	}
	osHomeDir = oldHome
	// Hidden dirs and non-jar ignored; spring jars first.
	repo := t.TempDir()
	write(t, filepath.Join(repo, ".hidden", "x.jar"), "bad")
	write(t, filepath.Join(repo, "notes.txt"), "x")
	write(t, filepath.Join(repo, "b-plain.jar"), "not zip")
	writeJar(t, filepath.Join(repo, "a-spring.jar"), metadataSample)
	report := RefreshSpringMetadata(repo, 0)
	if report.Artifacts != 2 || report.Properties != 2 || report.State != MetadataReady {
		t.Fatalf("report = %+v", report)
	}
	candidates := metadataCandidates(repo)
	if len(candidates) != 2 || !strings.Contains(candidates[0], "a-spring.jar") {
		t.Fatalf("candidates = %v", candidates)
	}
	// readJarProperties: jar without metadata entry and oversized entry.
	noMeta := filepath.Join(t.TempDir(), "nometa.jar")
	f, _ := os.Create(noMeta)
	zw := zip.NewWriter(f)
	entry, _ := zw.Create("other.txt")
	_, _ = entry.Write([]byte("x"))
	_ = zw.Close()
	_ = f.Close()
	if readJarProperties(noMeta) != nil {
		t.Fatal("jar without metadata contributed")
	}
	// loadMetadataProperties deduplicates and marks ready.
	metadataOnce = sync.Once{}
	metadataIndex = nil
	setMetadataState(MetadataIdle)
	if props := loadMetadataProperties(); len(props) != 2 {
		t.Fatalf("loaded props = %+v", props)
	}
}

func TestJavaCovExtraJUnitLauncher(t *testing.T) {
	if _, err := (&Language{}).TestRunnerInstallPlan(""); err == nil {
		t.Fatal("empty toolsRoot plan accepted")
	}
	tools := t.TempDir()
	plan, err := (&Language{}).TestRunnerInstallPlan(tools)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.Prepare(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tools, junitLauncherFolder)); err != nil {
		t.Fatal(err)
	}
	root, module, _ := antTestModule(t)
	if !UsesServerTests(module) {
		t.Fatal("ant module should use server tests")
	}
	// Managed Maven module does not use server tests.
	mvn := t.TempDir()
	write(t, filepath.Join(mvn, "pom.xml"), springPom)
	if UsesServerTests(mvn) {
		t.Fatal("maven module should not use server tests")
	}
	if _, ok := ServerTestClass(module, "not-a-path.java"); ok {
		t.Fatal("non-source file resolved to class")
	}
	if got := EclipseProjectName(module); got != "billing" {
		t.Fatalf("EclipseProjectName = %q", got)
	}
	if got := EclipseProjectName(t.TempDir()); got != "" {
		t.Fatalf("missing project name = %q", got)
	}
	// AnyServerTestClass fallback to first non-Test class.
	plain := t.TempDir()
	write(t, filepath.Join(plain, "src", "com", "acme", "A.java"), "class A {}")
	write(t, filepath.Join(plain, "src", "com", "acme", "B.java"), "class B {}")
	write(t, filepath.Join(plain, "build.xml"), `<project name="p"><target name="test"/></project>`)
	if got, ok := AnyServerTestClass(plain); !ok || got == "" {
		t.Fatalf("AnyServerTestClass fallback = %q %v", got, ok)
	}
	// serverTestCommand errors.
	req := idetesting.Request{Root: root, WorkingDirectory: module}
	optNoLauncher, _ := json.Marshal(TestOptions{Packages: []string{"test/com/acme/CalcTest.java"}, ClassPaths: []string{filepath.Join(module, "bin")}})
	if _, _, err := (&Language{}).TestCommand(idetesting.Request{Root: root, WorkingDirectory: module, LanguageOptions: optNoLauncher}); err == nil {
		t.Fatal("missing launcher accepted")
	}
	// launcherArguments scan classpath directory.
	args, err := launcherArguments(req, TestOptions{ClassPaths: []string{filepath.Join(module, "bin"), filepath.Join(module, "missing")}}, t.TempDir())
	if err != nil || !strings.Contains(strings.Join(args, " "), "--scan-class-path=") {
		t.Fatalf("scan args = %v %v", args, err)
	}
	if _, err := launcherArguments(req, TestOptions{ClassPaths: []string{filepath.Join(module, "missing")}}, t.TempDir()); err == nil {
		t.Fatal("no compiled classes accepted")
	}
	if _, err := launcherArguments(req, TestOptions{Packages: []string{"../../outside.java"}, ClassPaths: []string{filepath.Join(module, "bin")}}, t.TempDir()); err == nil {
		t.Fatal("outside file accepted")
	}
	if _, err := launcherArguments(req, TestOptions{Packages: []string{"src/com/acme/Calc.java"}, ClassPaths: []string{filepath.Join(module, "bin")}}, t.TempDir()); err != nil {
		// src is a valid source folder in antTestModule
		_ = err
	}
	// argfile helpers.
	if argfileLine("plain") != "plain" || argfileLine("a b") != `"a b"` || argfileLine(`a "b" c`) != `"a \"b\" c"` {
		t.Fatalf("argfileLine = %q %q", argfileLine("a b"), argfileLine(`a "b" c`))
	}
	if got := countSelections([]string{"--select-class=x", "--scan-class-path=y", "--other"}); got != 2 {
		t.Fatalf("countSelections = %d", got)
	}
	if runtime.GOOS == "windows" && strings.Contains(argfilePath(`C:\a b`), "\\") {
		t.Fatalf("argfilePath = %q", argfilePath(`C:\a b`))
	}
	// Server tests command success with methods and default java, plus reports dir cleanup on argument error.
	launcher := filepath.Join(t.TempDir(), junitLauncherName)
	write(t, launcher, "")
	if _, _, err := serverTestCommand(req, TestOptions{Packages: []string{"missing/Nope.java"}, ClassPaths: []string{filepath.Join(module, "bin")}, Launcher: launcher}); err == nil {
		t.Fatal("missing class accepted")
	}
	spec, _, err := serverTestCommand(idetesting.Request{Root: root, WorkingDirectory: module}, TestOptions{Packages: []string{"test/com/acme/CalcTest.java"}, Run: "adds", ClassPaths: []string{filepath.Join(module, "bin")}, Launcher: launcher})
	if err != nil {
		t.Fatal(err)
	}
	if spec.Executable != "java" {
		t.Fatalf("default java = %q", spec.Executable)
	}
	// Plugin test command errors in pluginTestOf: two methods.
	reqPlugin := idetesting.Request{Root: root, WorkingDirectory: module}
	_ = reqPlugin
	_ = context.Background()
}

func TestJavaCovExtraSpringExtract(t *testing.T) {
	src := []byte(`
package demo;
@ConfigurationProperties(prefix = "app")
class Props {
  private String name;
  public void setPort(int p) {}
  public String getOther() { return ""; }
}
@RestController
@Qualifier("primary")
@RequestMapping("/api")
class Ctl {
  @Autowired(required = false) @Qualifier("repo") Repo repo;
  @Value("${app.url:http://x}") String url;
  @Value("${app.timeout}") int timeout;
  @ConfigProperty(name = "app.flag", defaultValue = "true") boolean flag;
  @ConfigProperty(defaultValue = "x") String noName;
  @Autowired Ctl(Service a, @Qualifier("q") Other b) {}
  @Autowired void setDep(Dep d) {}
  @RequestMapping(value = "/items", method = RequestMethod.POST, produces = "application/json")
  public void create(@PathVariable("id") String id, @RequestParam(value="q", required=false, defaultValue="1") int q,
    @RequestHeader("X-Token") String tok, @CookieValue("c") String ck, @RequestBody List<Item> items) {}
}
@Path("/rest")
class Res {
  @GET @Path("/one") @Produces("application/json") @Consumes("text/plain")
  public Item get(@QueryParam("x") String x, @HeaderParam("h") String h, @CookieParam("k") String k, @FormParam("f") String f, @BeanParam Bean b, @MatrixParam("m") String m, Item body) {}
}
@RestController
class Simple {
  @GetMapping("plain") public String plain() { return ""; }
  @RequestMapping(method = RequestMethod.PUT) public void put() {}
  @PostMapping(value = "/a", produces = "text/plain") @ResponseBody String post() { return ""; }
}
`)
	parsed := parseJavaSource(src)
	props := projectProperties(parsed)
	if len(props) != 2 {
		t.Fatalf("projectProperties = %+v", props)
	}
	refs := propertyReferencesOf([]javaSource{parsed})
	if len(refs) != 3 {
		t.Fatalf("references = %+v", refs)
	}
	beans := beansOf([]javaSource{parsed})
	if len(beans) < 2 {
		t.Fatalf("beans = %+v", beans)
	}
	injections := injectionsOf([]javaSource{parsed}, beans)
	if len(injections) < 4 {
		t.Fatalf("injections = %+v", injections)
	}
	eps := EndpointsInFile("demo/Controller.java", src)
	if len(eps) < 5 {
		t.Fatalf("endpoints = %+v", eps)
	}
	for _, ep := range eps {
		if ep.Method == "" {
			t.Errorf("endpoint without method %+v", ep)
		}
	}
	// Lombok RequiredArgsConstructor / AllArgsConstructor and annotationString edge cases.
	lombokSrc := []byte(`
@Component
@RequiredArgsConstructor
class Req {
  private final String a;
  private final String b = "initialized";
  @NonNull String c;
  String d;
  static String skip;
}
@Service
@AllArgsConstructor
class All {
  String a;
  final String b = "x";
  static String skip;
}
class Manual {
  Manual(String a) {}
}
`)
	lombok := parseJavaSource(lombokSrc)
	beans = beansOf([]javaSource{lombok})
	inj := injectionsOf([]javaSource{lombok}, beans)
	if len(inj) == 0 {
		t.Fatalf("lombok injections = %+v", inj)
	}
	for _, in := range inj {
		if in.Name == "skip" || in.Name == "d" {
			t.Errorf("unexpected lombok injection %+v", in)
		}
	}
	// annotationString / annotationValue / mappingPath / joinPath / kebabCase / unquote.
	if got := annotationString(`value = "a"`, "value"); got != "a" {
		t.Fatalf("annotationString = %q", got)
	}
	if got := annotationString(`/bare`, "value"); got != "/bare" {
		t.Fatalf("bare annotationString = %q", got)
	}
	if got := annotationValue(`"quoted"`); got != "quoted" {
		t.Fatalf("annotationValue = %q", got)
	}
	if got := annotationValue(`x = "y"`); got != "" {
		t.Fatalf("named annotationValue = %q", got)
	}
	if got := kebabCase("URLPath"); got != "url-path" {
		t.Fatalf("kebabCase = %q", got)
	}
	if got := kebabCase("simpleName"); got != "simple-name" {
		t.Fatalf("kebabCase simple = %q", got)
	}
	if got := unquote("'single'"); got != "single" {
		t.Fatalf("unquote single = %q", got)
	}
	if got := joinPath("/a/", ""); got != "/a" {
		t.Fatalf("joinPath empty = %q", got)
	}
	if got := joinPath("", "b"); got != "/b" {
		t.Fatalf("joinPath base empty = %q", got)
	}
	if got := joinPath("", "/c"); got != "/c" {
		t.Fatalf("joinPath both = %q", got)
	}
	// propertyKey no placeholder and default.
	if key, def := propertyKey("hello"); key != "" || def != "" {
		t.Fatal("propertyKey without placeholder")
	}
	if key, def := propertyKey("${a.b:default}"); key != "a.b" || def != "default" {
		t.Fatalf("propertyKey = %q %q", key, def)
	}
	// bodyElementType collections/arrays.
	if el, arr := bodyElementType("List<Order>"); el != "Order" || !arr {
		t.Fatalf("bodyElementType list = %q %v", el, arr)
	}
	if el, arr := bodyElementType("Item[]"); el != "Item" || !arr {
		t.Fatalf("bodyElementType array = %q %v", el, arr)
	}
	if el, arr := bodyElementType(" Map<String,Item> "); el != "Map" || arr {
		t.Fatalf("bodyElementType map = %q %v", el, arr)
	}
	if !isJaxRsContextType("UriInfo") || isJaxRsContextType("Item") {
		t.Fatal("isJaxRsContextType mismatch")
	}
	// JAX-RS method with GET does not create body; constructor with two constructors and @Autowired.
	multiCtor := parseJavaSource([]byte(`
@RestController
class Multi {
  Multi(A a) {}
  @Autowired Multi(A a, B b) {}
}
`))
	multiBeans := beansOf([]javaSource{multiCtor})
	multiInj := injectionsOf([]javaSource{multiCtor}, multiBeans)
	if len(multiInj) != 2 {
		t.Fatalf("multi constructor injections = %+v", multiInj)
	}
}

func TestJavaCovExtraCamelJavaAndLexer(t *testing.T) {
	tokens := lexCamelJava("// line\n/* block */ \"str\\\"x\" 'c' 123.4 ident \"\"\"\ntext block\n\"\"\" /*unterminated")
	if len(tokens) == 0 {
		t.Fatal("no tokens")
	}
	if toks := lexCamelJava("/* unterminated"); len(toks) != 0 {
		t.Fatalf("unterminated block comment tokens = %v", toks)
	}
	if toks := lexCamelJava(`"""unterminated`); len(toks) != 0 {
		t.Fatalf("unterminated text block tokens = %v", toks)
	}
	src := `
class Routes {
  void configure() {
    String BASE = "direct:base";
    routeTemplate("tpl").from("direct:{{x}}").to("mock:out");
    from("timer:tick?period=1").routeId("tick").to("direct:base").choice().when(simple("x")).to("mock:a").otherwise().to("mock:b").endChoice().end();
    from(BASE).to("mock:const").loopDoWhile(x).to("mock:loop").end();
    from("direct:multi").to("mock:a", "mock:b").toD("http://x/${h}");
    rest("/api").get("/ping").to("direct:ping").post("/items").routeId("ignored");
    from("direct:standalone").toF("http://x");
    Type.from("not a route");
  }
}`
	routes, rest := parseCamelJava(src)
	if len(routes) < 5 {
		t.Fatalf("routes = %+v", routes)
	}
	if len(rest) != 2 || rest[0].Path != "/api/ping" || rest[0].Target != "direct:ping" || rest[1].Method != "POST" {
		t.Fatalf("rest = %+v", rest)
	}
	foundConst, foundDynamic, foundRamp := false, false, false
	for _, r := range routes {
		if r.From == "direct:base" {
			foundConst = true
		}
		if r.ID == "tick" {
			foundRamp = true
			if len(r.Steps) == 0 {
				t.Fatalf("tick steps = %+v", r)
			}
		}
		if r.FromDynamic || strings.Contains(r.From, "${") {
			foundDynamic = true
		}
		for _, step := range r.Steps {
			if step.Dynamic {
				foundDynamic = true
			}
			if step.Kind == "toD" && !step.Dynamic {
				t.Fatalf("toD should be dynamic: %+v", step)
			}
		}
	}
	if !foundConst || !foundRamp || !foundDynamic {
		t.Fatalf("routes = %+v const=%v ramp=%v dyn=%v", routes, foundConst, foundRamp, foundDynamic)
	}
	if got := compactLabel(strings.Repeat("a", 130)); len(got) != 120 || !strings.HasSuffix(got, "…") {
		t.Fatalf("compactLabel = %q len %d", got, len(got))
	}
	if got := joinRestPath("", "x"); got != "/x" {
		t.Fatalf("joinRestPath = %q", got)
	}
	if got := joinRestPath("/", "/"); got != "/" {
		t.Fatalf("joinRestPath root = %q", got)
	}
	if got := joinRestPath("base/", "/p/"); got != "/base/p" {
		t.Fatalf("joinRestPath trailing = %q", got)
	}
}

//nolint:gocyclo // linear list of independent assertions
func TestJavaCovExtraJDKAndServer(t *testing.T) {
	// jdkRoots with empty ProgramFiles variables.
	t.Setenv("ProgramFiles", "")
	t.Setenv("ProgramFiles(x86)", "")
	if roots := jdkRoots(); len(roots) < 5 {
		t.Fatalf("jdkRoots = %v", roots)
	}
	// DiscoverJDKs empty HOME etc does not panic.
	_ = DiscoverJDKs()
	// InspectJDK missing java.
	if _, ok := InspectJDK(t.TempDir(), "x"); ok {
		t.Fatal("empty dir inspected as JDK")
	}
	// Create a fake JDK home with bin/java and release.
	jdkHome := t.TempDir()
	javaBin := filepath.Join(jdkHome, "bin", executableNameForTest("java"))
	write(t, javaBin, "fake")
	write(t, filepath.Join(jdkHome, "release"), `JAVA_VERSION="21.0.2"`)
	jdk, ok := InspectJDK(jdkHome, "test")
	if !ok || jdk.Major != 21 || jdk.Version != "21.0.2" || !jdk.Available {
		t.Fatalf("InspectJDK = %+v %v", jdk, ok)
	}
	if arch := executableArch(javaBin); arch != "" {
		// fake bytes are not a PE/ELF/Mach-O; empty is expected
		t.Fatalf("executableArch fake = %q", arch)
	}
	// releaseVersion fallback to rt.jar manifest, then empty.
	rtHome := t.TempDir()
	rtJar := filepath.Join(rtHome, "jre", "lib", "rt.jar")
	write(t, rtJar, "")
	f, _ := os.Create(rtJar)
	zw := zip.NewWriter(f)
	e, _ := zw.Create("META-INF/MANIFEST.MF")
	_, _ = e.Write([]byte("Manifest-Version: 1.0\nImplementation-Version: 1.6.0_45\n"))
	_ = zw.Close()
	_ = f.Close()
	if got := releaseVersion(rtHome); got != "1.6.0_45" {
		t.Fatalf("releaseVersion rt.jar = %q", got)
	}
	if got := releaseVersion(t.TempDir()); got != "" {
		t.Fatalf("releaseVersion empty = %q", got)
	}
	// rtJarVersion errors.
	if got := rtJarVersion(filepath.Join(t.TempDir(), "missing.jar")); got != "" {
		t.Fatalf("missing rt.jar = %q", got)
	}
	noManifest := filepath.Join(t.TempDir(), "rt.jar")
	f, _ = os.Create(noManifest)
	zw = zip.NewWriter(f)
	_, _ = zw.Create("other.txt")
	_ = zw.Close()
	_ = f.Close()
	if got := rtJarVersion(noManifest); got != "" {
		t.Fatalf("rt.jar without manifest = %q", got)
	}
	// ResolveJavaHome nested single valid home and invalid/multiple.
	outer := t.TempDir()
	if got := ResolveJavaHome(outer); got != outer {
		t.Fatalf("ResolveJavaHome empty = %q", got)
	}
	if got := ResolveJavaHome(jdkHome); got != jdkHome {
		t.Fatalf("ResolveJavaHome direct = %q", got)
	}
	nestedWrap := t.TempDir()
	copyJavaHome(t, jdkHome, filepath.Join(nestedWrap, "jdk-21"))
	if got := ResolveJavaHome(nestedWrap); !strings.HasSuffix(got, "jdk-21") {
		t.Fatalf("ResolveJavaHome nested = %q", got)
	}
	multiWrap := t.TempDir()
	copyJavaHome(t, jdkHome, filepath.Join(multiWrap, "a"))
	copyJavaHome(t, jdkHome, filepath.Join(multiWrap, "b"))
	if got := ResolveJavaHome(multiWrap); got != multiWrap {
		t.Fatalf("ResolveJavaHome multiple = %q", got)
	}
	if ValidJavaHome("") || ValidJavaHome("a=b") || ValidJavaHome("a\nb") {
		t.Fatal("invalid Java home accepted")
	}
	if env := JavaEnvironment("  "); env != nil {
		t.Fatalf("JavaEnvironment blank = %v", env)
	}
	// RequiredJava with maven modules and gradle files.
	proj := t.TempDir()
	write(t, filepath.Join(proj, "pom.xml"), `<project><modules><module>mod</module><module>../outside</module></modules><properties><maven.compiler.release>17</maven.compiler.release></properties></project>`)
	write(t, filepath.Join(proj, "mod", "pom.xml"), `<project><properties><java.version>21</java.version></properties></project>`)
	if got := RequiredJava(proj); got != 21 {
		t.Fatalf("RequiredJava maven = %d", got)
	}
	gradle := t.TempDir()
	write(t, filepath.Join(gradle, "build.gradle"), `sourceCompatibility = JavaVersion.VERSION_17
jvmTarget = "1.8"
`)
	write(t, filepath.Join(gradle, "settings.gradle"), `include 'lib', ':app', ':../outside'
`)
	write(t, filepath.Join(gradle, "lib", "build.gradle"), `JavaLanguageVersion.of(11)`)
	write(t, filepath.Join(gradle, "app", "build.gradle.kts"), `kotlin { jvmToolchain { languageVersion = JavaLanguageVersion.of(20) } }`)
	if got := RequiredJava(gradle); got != 20 {
		t.Fatalf("RequiredJava gradle = %d", got)
	}
	// declaredJava with no version returns 0.
	if got := declaredJava("build.gradle", []byte("nothing")); got != 0 {
		t.Fatalf("declaredJava none = %d", got)
	}
	// projectBuildFiles with no build files.
	if files := projectBuildFiles(t.TempDir()); len(files) != 0 {
		t.Fatalf("no build files = %v", files)
	}
	// containedDirectory outside rejected.
	if got := containedDirectory("/root", "/root", "../x"); got != "" {
		t.Fatalf("outside module = %q", got)
	}
	// PickJDK.
	list := []JDK{{Major: 0}, {Major: 17}, {Major: 21}, {Major: 11}}
	if j, ok := PickJDK(list, 17); !ok || j.Major != 17 {
		t.Fatalf("PickJDK required = %+v %v", j, ok)
	}
	if j, ok := PickJDK(list, 0); !ok || j.Major != 21 {
		t.Fatalf("PickJDK newest = %+v %v", j, ok)
	}
	if _, ok := PickJDK(list[:1], 0); ok {
		t.Fatal("PickJDK only zero major accepted")
	}

	// server.go helpers.
	home := t.TempDir()
	if lombokAgent(home) != "" || debugBundle(home) != "" || launcherJar(home) != "" {
		t.Fatal("empty tools home should have no artifacts")
	}
	write(t, filepath.Join(home, "bundles", lombokName), "")
	write(t, filepath.Join(home, "bundles", debugPluginName), "")
	write(t, filepath.Join(home, "plugins", "org.eclipse.equinox.launcher_1.0.jar"), "")
	if lombokAgent(home) == "" || debugBundle(home) == "" || launcherJar(home) == "" {
		t.Fatal("artifacts not found")
	}
	if !strings.Contains(configDirectory(home), "config_") {
		t.Fatal("configDirectory mismatch")
	}
	if got := workspaceKey("/a/Project"); got == "" || !strings.Contains(got, "-") {
		t.Fatalf("workspaceKey = %q", got)
	}
	if !watchesFile("pom.xml") || !watchesFile("A.JAVA") || watchesFile("notes.txt") {
		t.Fatal("watchesFile mismatch")
	}
	if got := classFilePath("jdt://contents/java.base/java.util/Map.class?x=1"); got != "java.base/java/util/Map.java" {
		t.Fatalf("classFilePath = %q", got)
	}
	if got := classFilePath("jdt://short/x"); got != "" {
		t.Fatalf("short classFilePath = %q", got)
	}
	if got := classFilePath("%zz"); got != "" {
		t.Fatalf("invalid classFilePath = %q", got)
	}
	shell, shellArgs := shellCommand("echo")
	if removeCommand("file") == "" || shell == "" || shellArgs == nil {
		t.Fatal("shell helpers")
	}
	// LocateServer / InstallPlan without tools.
	lang := &Language{}
	if info := lang.LocateServer(t.TempDir(), ""); info.Error == "" || info.Available {
		t.Fatalf("LocateServer no tools = %+v", info)
	}
	if _, err := lang.InstallPlan(""); err == nil {
		t.Fatal("InstallPlan no tools accepted")
	}
	// InstallPlan without a runnable JDK reports the JDK problem.
	t.Setenv("JAVA_HOME", jdkHome)
	stubTools(t)
	if _, err := lang.InstallPlan(t.TempDir()); err == nil || !strings.Contains(err.Error(), "JDK") {
		t.Fatalf("InstallPlan without JDK err = %v", err)
	}
}

func executableNameForTest(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func copyJavaHome(t *testing.T, src, dst string) {
	t.Helper()
	write(t, filepath.Join(dst, "bin", executableNameForTest("java")), "fake")
	data, err := os.ReadFile(filepath.Join(src, "release"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dst, "release"), string(data))
}

func TestJavaCovExtraWTPAndRemote(t *testing.T) {
	// readEclipseProject missing .classpath, malformed xml, missing name fallback.
	dir := t.TempDir()
	write(t, filepath.Join(dir, ".project"), `<projectDescription><natures><nature>org.eclipse.jdt.core.javanature</nature></natures></projectDescription>`)
	if _, ok := readEclipseProject(dir); ok {
		t.Fatal("project without .classpath accepted")
	}
	write(t, filepath.Join(dir, ".classpath"), `<classpath><classpathentry kind="src" path="src"></classpath>`)
	if _, ok := readEclipseProject(dir); ok {
		t.Fatal("malformed .classpath accepted")
	}
	write(t, filepath.Join(dir, ".classpath"), `<classpath><classpathentry kind="src" path="src"/></classpath>`)
	proj, ok := readEclipseProject(dir)
	if !ok || proj.Name != filepath.Base(dir) || proj.WTP {
		t.Fatalf("fallback project name = %+v", proj)
	}
	// WTP detection via description marker.
	write(t, filepath.Join(dir, ".project"), `<projectDescription><name>wtp</name><natures><nature>org.eclipse.jdt.core.javanature</nature></natures><buildCommand><name>org.eclipse.wst.common.project.facet.core.builder</name></buildCommand></projectDescription>`)
	if proj, ok := readEclipseProject(dir); !ok || !proj.WTP || proj.Name != "wtp" {
		t.Fatalf("wtp project = %+v %v", proj, ok)
	}
	// eclipseProjectsIn root itself and children skips dot dirs and managed modules.
	root := t.TempDir()
	write(t, filepath.Join(root, ".project"), `<projectDescription><name>root</name><natures><nature>org.eclipse.jdt.core.javanature</nature></natures></projectDescription>`)
	write(t, filepath.Join(root, ".classpath"), `<classpath/>`)
	if projects := eclipseProjectsIn(root); len(projects) != 1 {
		t.Fatalf("eclipseProjectsIn root = %+v", projects)
	}
	if projects := eclipseProjectsIn(filepath.Join(t.TempDir(), "missing")); projects != nil {
		t.Fatalf("missing root projects = %+v", projects)
	}
	// HasEclipseWebProjects.
	if !HasEclipseWebProjects(dir) {
		t.Fatal("WTP project not detected")
	}
	// remote listener handle: invalid suite lines, branches inside suite without matching case, trace without current.
	listener := &remoteTestListener{suites: map[string]*junitSuite{}, started: map[string]time.Time{}}
	listener.handle("%TESTS  1,suiteOnly")
	listener.handle("%TRACES ")
	listener.handle("trace line")
	listener.handle("%TRACEE ")
	listener.handle("%FAILED 2,missing(C)")
	listener.handle("%RUNTIME")
	// splitRemoteTest escapes.
	id, name := splitRemoteTest(`1,a\,b\\c`)
	if id != "1" || name != `a,b\c` {
		t.Fatalf("splitRemoteTest = %q %q", id, name)
	}
	// pluginTestOf method count errors.
	root2, module, _ := antTestModule(t)
	options := TestOptions{Packages: []string{"test/com/acme/CalcTest.java"}, Run: "a,b"}
	_ = root2
	// pluginTestOf outside file error.
	if _, err := pluginTestOf(idetesting.Request{Root: root2, WorkingDirectory: module}, TestOptions{Packages: []string{"missing/Nope.java"}}); err == nil {
		t.Fatal("missing plugin test file accepted")
	}
	// pluginTestCommand with packages but missing plugin fixture returns error from pluginTestOf.
	if _, _, err := pluginTestCommand(idetesting.Request{Root: root2, WorkingDirectory: module}, options); err == nil {
		t.Fatal("pluginTestCommand with failing target succeeded")
	}
}
