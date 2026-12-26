package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

const jcovCamelPom = `<project>
  <properties><camel.version>4.14.0</camel.version></properties>
  <dependencies>
    <dependency><groupId>org.apache.camel</groupId><artifactId>camel-main</artifactId><version>${camel.version}</version></dependency>
  </dependencies>
</project>`

const jcovCamelRoute = "- route:\n    id: orders\n    from:\n      uri: timer:orders\n      steps:\n        - to: direct:audit\n"

func jcovOpenCamelProject(t *testing.T, withPom bool) (*Service, Session, string) {
	t.Helper()
	root := t.TempDir()
	if withPom {
		jcovWrite(t, root, "pom.xml", jcovCamelPom)
	}
	jcovWrite(t, root, "src/main/resources/orders.camel.yaml", jcovCamelRoute)
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	service.toolsRoot = t.TempDir()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	return service, session, root
}

func TestCamelCatalogPlanPreviewAndComponent(t *testing.T) {
	service, session, root := jcovOpenCamelProject(t, true)
	id := string(session.ID)

	// Session and non-Camel project errors.
	if _, err := service.camelCatalogPlan("missing"); err == nil {
		t.Fatal("missing session must fail")
	}
	emptyRoot := t.TempDir()
	empty, err := service.OpenProject(emptyRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.camelCatalogPlan(string(empty.ID)); err == nil || !strings.Contains(err.Error(), "does not use Apache Camel") {
		t.Fatalf("non-Camel project plan = %v", err)
	}

	plan, err := service.PreviewCamelCatalogInstall(id)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Task != "camel-catalog" || !strings.Contains(plan.Command, "4.14.0") {
		t.Fatalf("catalog plan = %+v", plan)
	}

	// A project with routes but no version cannot produce a plan.
	routeOnly, routeSession, _ := jcovOpenCamelProject(t, false)
	if _, err := routeOnly.PreviewCamelCatalogInstall(string(routeSession.ID)); err == nil || !strings.Contains(err.Error(), "cannot be resolved") {
		t.Fatalf("versionless plan = %v", err)
	}

	// Install needs confirmation, a real session and a trusted project.
	if _, err := service.InstallCamelCatalog(id, false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("unconfirmed install = %v", err)
	}
	if _, err := service.InstallCamelCatalog("missing", true); err == nil {
		t.Fatal("missing session install must fail")
	}
	if _, err := service.InstallCamelCatalog(id, true); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("untrusted install = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	originalTools := service.toolsRoot
	service.toolsRoot = ""
	if _, err := service.InstallCamelCatalog(id, true); err == nil || !strings.Contains(err.Error(), "tools folder") {
		t.Fatalf("install without tools root = %v", err)
	}
	service.toolsRoot = originalTools

	// Catalog components: missing session, missing catalog, unknown and known scheme.
	if _, err := service.CamelComponent("missing", "4.14.0", "kafka"); err == nil {
		t.Fatal("missing session must fail")
	}
	if _, err := service.CamelComponent(id, "bad", "kafka"); err == nil {
		t.Fatal("invalid version must fail")
	}
	if _, err := service.CamelComponent(id, "4.14.0", "kafka"); err == nil || !strings.Contains(err.Error(), "not downloaded") {
		t.Fatalf("missing catalog = %v", err)
	}
	jcovCamelCatalog(t, service.toolsRoot, "4.14.0")
	kafka, err := service.CamelComponent(id, "4.14.0", "kafka")
	if err != nil || kafka.Scheme != "kafka" || len(kafka.Options) != 2 {
		t.Fatalf("kafka component = %+v, %v", kafka, err)
	}
	if _, err := service.CamelComponent(id, "4.14.0", "unknown"); err == nil || !strings.Contains(err.Error(), "unknown Camel component") {
		t.Fatalf("unknown component = %v", err)
	}
	_ = root
}

func TestCamelDebugStatusPreviewInstallAndSetup(t *testing.T) {
	service, session, root := jcovOpenCamelProject(t, true)
	id := string(session.ID)

	if _, err := service.CamelDebugStatus("missing"); err == nil {
		t.Fatal("missing session must fail")
	}

	if _, err := service.CamelDebugStatus(id); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted Camel debug status = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}

	// Isolate the machine JDKs/PATH so ListJVMs deterministically fails.
	empty := t.TempDir()
	t.Setenv("JAVA_HOME", "")
	t.Setenv("ProgramFiles", empty)
	t.Setenv("ProgramFiles(x86)", empty)
	t.Setenv("USERPROFILE", empty)
	t.Setenv("HOME", empty)
	t.Setenv("PATH", empty)
	status, err := service.CamelDebugStatus(id)
	if err != nil {
		t.Fatal(err)
	}
	// JDKs in system folders such as /usr/lib/jvm cannot be hidden, so the Java check follows the lookup itself.
	_, javaErr := java.CamelDebugJava("")
	if status.Installed || (status.JavaError == "") != (javaErr == nil) || status.JVMError == "" {
		t.Fatalf("isolated status = %+v, Java lookup = %v", status, javaErr)
	}
	if len(status.Modules) != 1 || len(status.Modules[0].Missing) != 1 {
		t.Fatalf("modules = %+v", status.Modules)
	}

	// A project JDK 17 makes the adapter available and needs no fallback JVM.
	jdk := jcovJDK(t, "17.0.9")
	if err := service.SetJavaJDK(id, jdk); err != nil {
		t.Fatal(err)
	}
	jar := java.CamelDebuggerJar(service.toolsRoot)
	if err := os.MkdirAll(filepath.Dir(jar), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jar, []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Keep PATH empty for JVM listing, but the project JDK answers the Java check.
	status, err = service.CamelDebugStatus(id)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Installed || status.JavaError != "" {
		t.Fatalf("status with project JDK = %+v", status)
	}

	// Preview and install validation.
	if _, err := service.PreviewCamelDebuggerInstall("missing"); err == nil {
		t.Fatal("preview for missing session must fail")
	}
	plan, err := service.PreviewCamelDebuggerInstall(id)
	if err != nil || plan.Task != "camel-debugger" {
		t.Fatalf("debugger plan = %+v, %v", plan, err)
	}
	if _, err := service.InstallCamelDebugger(id, false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("unconfirmed install = %v", err)
	}
	if _, err := service.InstallCamelDebugger("missing", true); err == nil {
		t.Fatal("missing session install must fail")
	}
	// Revoca la fiducia: l'install deve fallire con "trust".
	if _, err := service.SetToolAuthorization(id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := service.InstallCamelDebugger(id, true); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("untrusted install = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	originalTools := service.toolsRoot
	service.toolsRoot = ""
	if _, err := service.InstallCamelDebugger(id, true); err == nil || !strings.Contains(err.Error(), "tools folder") {
		t.Fatalf("install without tools root = %v", err)
	}
	service.toolsRoot = originalTools

	// Setup preview for the real module and for an unknown one.
	if _, err := service.CamelDebugSetup("missing", "."); err == nil {
		t.Fatal("setup for missing session must fail")
	}
	if _, err := service.CamelDebugSetup(id, "not-a-module"); err == nil || !strings.Contains(err.Error(), "not a Camel module") {
		t.Fatalf("unknown module = %v", err)
	}
	change, err := service.CamelDebugSetup(id, status.Modules[0].Root)
	if err != nil {
		t.Fatal(err)
	}
	if len(change.Files) != 1 || !strings.Contains(change.Files[0].NewContent, "camel-debug") {
		t.Fatalf("setup change = %+v", change)
	}
	_ = root
}

func TestCamelStartDebugAndJBangConfiguration(t *testing.T) {
	service, session, root := jcovOpenCamelProject(t, true)
	id := string(session.ID)

	// StartCamelDebug validation paths.
	if _, err := service.StartCamelDebug("missing", java.CamelDebugTarget{PID: 1}); err == nil {
		t.Fatal("missing session must fail")
	}
	if _, err := service.StartCamelDebug(id, java.CamelDebugTarget{PID: 1}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted debug = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartCamelDebug(id, java.CamelDebugTarget{PID: 1}); err == nil || !strings.Contains(err.Error(), "install the Camel route debugger") {
		t.Fatalf("missing jar = %v", err)
	}
	jdk := jcovJDK(t, "17.0.9")
	if err := service.SetJavaJDK(id, jdk); err != nil {
		t.Fatal(err)
	}
	jar := java.CamelDebuggerJar(service.toolsRoot)
	if err := os.MkdirAll(filepath.Dir(jar), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jar, []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartCamelDebug(id, java.CamelDebugTarget{}); err == nil || !strings.Contains(err.Error(), "choose a running Camel JVM") {
		t.Fatalf("invalid target = %v", err)
	}
	// A valid target reaches the DAP manager; the placeholder JVM cannot start, so it fails quickly.
	if _, err := service.StartCamelDebug(id, java.CamelDebugTarget{PID: 1}); err == nil {
		t.Fatal("placeholder JVM must not start a debug session")
	}

	// CamelJBangConfiguration: missing session, Maven project, missing tools, and a runnable route project.
	if _, err := service.CamelJBangConfiguration("missing"); err == nil {
		t.Fatal("missing session must fail")
	}
	if _, err := service.CamelJBangConfiguration(id); err == nil || !strings.Contains(err.Error(), "builds with Maven or Gradle") {
		t.Fatalf("Maven Camel project = %v", err)
	}
	routeService, routeSession, _ := jcovOpenCamelProject(t, false)
	routeID := string(routeSession.ID)
	empty := t.TempDir()
	t.Setenv("PATH", empty)
	if _, err := routeService.CamelJBangConfiguration(routeID); err == nil || !strings.Contains(err.Error(), "Camel JBang is not installed") {
		t.Fatalf("missing JBang = %v", err)
	}
	// A fake executable on PATH makes the configuration resolvable.
	bin := t.TempDir()
	name := "camel"
	if filepath.Separator == '\\' {
		name = "camel.exe"
	}
	fake := filepath.Join(bin, name)
	if err := os.WriteFile(fake, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	config, err := routeService.CamelJBangConfiguration(routeID)
	if err != nil || config.Target != "camel" || config.Kind != "command" {
		t.Fatalf("JBang config = %+v, %v", config, err)
	}
	_ = root
}
