package codestudio

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/eclipsepde"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

func jcovMergeEvents(events <-chan EventEnvelope, want func(EventEnvelope) bool, timeout time.Duration) []EventEnvelope {
	var got []EventEnvelope
	deadline := time.After(timeout)
	for {
		select {
		case event := <-events:
			got = append(got, event)
			if want(event) {
				return got
			}
		case <-deadline:
			return got
		}
	}
}

func TestJavaOsgiProjectJVMAppsAndTrustedRoot(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	emptyRoot := t.TempDir()
	empty, err := service.OpenProject(emptyRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.IsJavaOsgiProject("missing"); err == nil {
		t.Fatal("missing session must fail")
	}
	if ok, err := service.IsJavaOsgiProject(string(empty.ID)); err != nil || ok {
		t.Fatalf("plain project IsJavaOsgiProject = %v, %v", ok, err)
	}
	if _, err := service.ListJavaOsgiApps("missing"); err == nil {
		t.Fatal("missing session apps must fail")
	}
	if _, err := service.ListJavaOsgiApps(string(empty.ID)); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted apps = %v", err)
	}

	root := t.TempDir()
	jcovWriteBundle(t, root, "com.acme.app")
	jcovWrite(t, root, "com.acme.app/app.product", `<product id="com.acme.product" application="org.eclipse.ui.ide.workbench"><plugins><plugin id="com.acme.app"/></plugins></product>`)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if ok, err := service.IsJavaOsgiProject(id); err != nil || !ok {
		t.Fatalf("bundle project = %v, %v", ok, err)
	}
	if _, err := service.StartJavaOsgiBuild(id); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted build = %v", err)
	}
	if _, err := service.osgiJVM(session); err == nil || !strings.Contains(err.Error(), "Select JDK") {
		t.Fatalf("osgiJVM without selection = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	goodJDK := jcovJDK(t, "1.8.0_999")
	if err := service.SetJavaJDK(id, goodJDK); err != nil {
		t.Fatal(err)
	}
	jvm, err := service.osgiJVM(session)
	if err != nil || jvm.Major != 8 || jvm.Binary == "" {
		t.Fatalf("osgiJVM = %+v, %v", jvm, err)
	}
	apps, err := service.ListJavaOsgiApps(id)
	if err != nil || len(apps) != 1 || apps[0].Name != "app" {
		t.Fatalf("apps = %+v, %v", apps, err)
	}
	// Invalid target path.
	if _, err := service.SetJavaOsgiTarget(id, filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing target path must fail")
	}
}

func TestJavaOsgiBuildErrorsStepsAndAfterStep(t *testing.T) {
	events := make(chan EventEnvelope, 256)
	service := NewService(&memoryStore{}, func(event EventEnvelope) {
		select {
		case events <- event:
		default:
		}
	})
	t.Cleanup(service.Shutdown)

	root := t.TempDir()
	jcovWriteBundle(t, root, "app", "Export-Package: app")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.StartJavaOsgiBuild("missing"); err == nil {
		t.Fatal("missing session build must fail")
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	// Modern JVM fast failure.
	if err := service.SetJavaJDK(id, jcovJDK(t, "25.0.1")); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartJavaOsgiBuild(id); err == nil || !strings.Contains(err.Error(), "Eclipse compiler needs a JVM up to Java 8") {
		t.Fatalf("java 25 build = %v", err)
	}
	if err := service.SetJavaJDK(id, jcovJDK(t, "1.8.0_999")); err != nil {
		t.Fatal(err)
	}
	// Missing target.
	if _, err := service.StartJavaOsgiBuild(id); err == nil || !strings.Contains(err.Error(), "target platform") {
		t.Fatalf("build without target = %v", err)
	}
	// Target without the Eclipse compiler.
	noCompiler := t.TempDir()
	jcovWriteBundleJar(t, filepath.Join(noCompiler, "plugins", "org.eclipse.osgi_3.9.1.jar"), "Manifest-Version: 1.0\nBundle-SymbolicName: org.eclipse.osgi\nBundle-Version: 1.0.0\n")
	if _, err := service.SetJavaOsgiTarget(id, noCompiler); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartJavaOsgiBuild(id); err == nil || !strings.Contains(err.Error(), "org.eclipse.jdt.core") {
		t.Fatalf("build without compiler = %v", err)
	}

	target := jcovOsgiTarget(t, false)
	if _, err := service.SetJavaOsgiTarget(id, target); err != nil {
		t.Fatal(err)
	}
	// A bundle whose dependencies are missing is skipped: no step at all.
	brokenRoot := t.TempDir()
	jcovWriteBundle(t, brokenRoot, "broken", "Require-Bundle: com.missing")
	brokenService := NewService(&memoryStore{}, nil)
	t.Cleanup(brokenService.Shutdown)
	brokenSession, err := brokenService.OpenProject(brokenRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := brokenService.SetToolAuthorization(string(brokenSession.ID), true); err != nil {
		t.Fatal(err)
	}
	if err := brokenService.SetJavaJDK(string(brokenSession.ID), jcovJDK(t, "1.8.0_999")); err != nil {
		t.Fatal(err)
	}
	if _, err := brokenService.SetJavaOsgiTarget(string(brokenSession.ID), target); err != nil {
		t.Fatal(err)
	}
	if _, err := brokenService.StartJavaOsgiBuild(string(brokenSession.ID)); err == nil || !strings.Contains(err.Error(), "no bundle can compile") {
		t.Fatalf("broken build = %v", err)
	}

	// A binary bundle (no source folders) has no steps and no skipped problems.
	binaryRoot := t.TempDir()
	binaryDir := filepath.Join(binaryRoot, "binary")
	jcovWrite(t, binaryDir, ".project", "<projectDescription><name>binary</name></projectDescription>")
	jcovWrite(t, binaryDir, "META-INF/MANIFEST.MF", "Manifest-Version: 1.0\nBundle-SymbolicName: binary\nBundle-Version: 1.0.0\n")
	jcovWrite(t, binaryDir, ".classpath", `<classpath><classpathentry kind="output" path="bin"/></classpath>`)
	binaryService := NewService(&memoryStore{}, nil)
	t.Cleanup(binaryService.Shutdown)
	binarySession, err := binaryService.OpenProject(binaryRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := binaryService.SetToolAuthorization(string(binarySession.ID), true); err != nil {
		t.Fatal(err)
	}
	if err := binaryService.SetJavaJDK(string(binarySession.ID), jcovJDK(t, "1.8.0_999")); err != nil {
		t.Fatal(err)
	}
	if _, err := binaryService.SetJavaOsgiTarget(string(binarySession.ID), target); err != nil {
		t.Fatal(err)
	}
	if _, err := binaryService.StartJavaOsgiBuild(string(binarySession.ID)); err == nil || !strings.Contains(err.Error(), "no bundle of this project has source folders") {
		t.Fatalf("binary build = %v", err)
	}

	// Already building.
	osgiBuilds.Store(session.ID, true)

	javaOsgiBuildErrorsStepsAndAfterStepPart2(t, session, service, id, events)
}

// javaOsgiBuildErrorsStepsAndAfterStepPart2 continues TestJavaOsgiBuildErrorsStepsAndAfterStep with the same fixtures.
func javaOsgiBuildErrorsStepsAndAfterStepPart2(t *testing.T, session Session, service *Service, id string, events chan EventEnvelope) {
	t.Helper()
	t.Cleanup(func() { osgiBuilds.Delete(session.ID) })
	if _, err := service.StartJavaOsgiBuild(id); err == nil || !strings.Contains(err.Error(), "already building") {
		t.Fatalf("concurrent build = %v", err)
	}
	osgiBuilds.Delete(session.ID)

	// startOsgiStep stops when the step cannot prepare its output folder.
	blocker := jcovWrite(t, t.TempDir(), "file", "not a directory")
	badPlan := &eclipsepde.BuildPlan{Steps: []eclipsepde.CompileStep{{
		Bundle: "app", Directory: blocker, Output: filepath.Join(blocker, "out"), Arguments: []string{},
	}}}
	if _, err := service.startOsgiStep(session, jvmFromHome(t, id, service), badPlan, 0, nil); err == nil {
		t.Fatal("startOsgiStep with impossible output must fail")
	}

	// afterOsgiStep: stopped build with diagnostics, plan problems, skipped entries and bytecode problems.
	outputDir := t.TempDir()
	plan := &eclipsepde.BuildPlan{
		Steps: []eclipsepde.CompileStep{{
			Bundle: "app", Output: outputDir, Environment: "JavaSE-1.6",
		}},
		Problems: []eclipsepde.Problem{
			{Severity: "error", Project: "app", Message: "missing dependency"},
			{Severity: "warning", Project: "app", Message: "warning"},
		},
		Skipped: []eclipsepde.Problem{{Severity: "error", Project: "other", Message: "skipped bundle"}},
	}
	// Write a class file above Java 6 to trigger BytecodeProblems.
	classData := make([]byte, 8)
	copy(classData, []byte{0xCA, 0xFE, 0xBA, 0xBE, 0, 0, 0, 52})
	if err := os.WriteFile(filepath.Join(outputDir, "New.class"), classData, 0o644); err != nil {
		t.Fatal(err)
	}
	osgiBuilds.Store(session.ID, true)
	service.afterOsgiStep(session, jvmFromHome(t, id, service), plan, 0, Execution{
		Status: "stopped", Diagnostics: []run.Diagnostic{{Severity: 1, Message: "compile error"}, {Severity: 2, Message: "warning"}},
	})
	if _, exists := osgiBuilds.Load(session.ID); exists {
		t.Fatal("afterOsgiStep must clear the running marker")
	}
	var finished *OsgiBuildEvent
	for _, event := range jcovMergeEvents(events, func(event EventEnvelope) bool {
		payload, ok := event.Payload.(OsgiBuildEvent)
		return ok && payload.Finished
	}, 3*time.Second) {
		if payload, ok := event.Payload.(OsgiBuildEvent); ok && payload.Finished {
			copied := payload
			finished = &copied
		}
	}
	if finished == nil {
		t.Fatal("afterOsgiStep must emit a finished event")
	}
	if !finished.Stopped || finished.Errors != 1 || finished.Done != 1 || finished.Total != 1 {
		t.Fatalf("finished event = %+v", finished)
	}
	joined := strings.Join(finished.Problems, " | ")
	for _, want := range []string{"missing dependency", "skipped bundle", "New.class"} {
		if !strings.Contains(joined, want) {
			t.Errorf("problems miss %q: %v", want, finished.Problems)
		}
	}
	if strings.Contains(joined, "warning") && !strings.Contains(joined, "missing dependency") {
		t.Fatalf("warnings must not be reported as errors: %v", finished.Problems)
	}

	// afterOsgiStep failure when the next step cannot start.
	chainPlan := &eclipsepde.BuildPlan{
		Steps: []eclipsepde.CompileStep{
			{Bundle: "one", Output: t.TempDir(), Environment: "JavaSE-1.6"},
			{Bundle: "two", Directory: blocker, Output: filepath.Join(blocker, "out")},
		},
	}
	osgiBuilds.Store(session.ID, true)
	service.afterOsgiStep(session, jvmFromHome(t, id, service), chainPlan, 0, Execution{Status: "exit"})
	time.Sleep(50 * time.Millisecond)
	if _, exists := osgiBuilds.Load(session.ID); exists {
		t.Fatal("a failed next step must clear the running marker")
	}
}

func jvmFromHome(t *testing.T, id string, service *Service) java.JDK {
	t.Helper()
	session, err := service.session(id)
	if err != nil {
		t.Fatal(err)
	}
	jvm, err := service.osgiJVM(session)
	if err != nil {
		t.Fatal(err)
	}
	return jvm
}

func TestJavaOsgiRunAppsAndDebugErrors(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	jcovWriteBundle(t, root, "com.acme.app")
	if err := os.MkdirAll(filepath.Join(root, "com.acme.app", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.StartJavaOsgiRun(id); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted run = %v", err)
	}
	if _, err := service.StartJavaOsgiApp(id, ""); err == nil || !strings.Contains(err.Error(), "choose a .product or .launch file") {
		t.Fatalf("empty app = %v", err)
	}
	if _, err := service.StartJavaOsgiDebug("missing", ""); err == nil {
		t.Fatal("missing session debug must fail")
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	// Debug with no language server installed fails with an actionable error on a plain Java project.
	plainRoot := t.TempDir()
	jcovWrite(t, plainRoot, "pom.xml", `<project><groupId>com.acme</groupId><artifactId>plain</artifactId><version>1</version></project>`)
	plainSession, err := service.OpenProject(plainRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetToolAuthorization(string(plainSession.ID), true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartJavaOsgiDebug(string(plainSession.ID), ""); err == nil || !strings.Contains(err.Error(), "Java language server is needed") {
		t.Fatalf("debug without JDT LS = %v", err)
	}
	// Run without a JDK.
	if _, err := service.StartJavaOsgiRun(id); err == nil || !strings.Contains(err.Error(), "Select JDK") {
		t.Fatalf("run without JDK = %v", err)
	}
	if err := service.SetJavaJDK(id, jcovJDKWithGoProgram(t, "1.8.0_999", jcovFakeVineflowerJava)); err != nil {
		t.Fatal(err)
	}
	// On a PDE workspace without a target the server is blocked, so debug reaches the framework launcher.
	if _, err := service.StartJavaOsgiDebug(id, ""); err == nil || !strings.Contains(err.Error(), "target platform") {
		t.Fatalf("debug without target = %v", err)
	}
	// Run without a target.
	if _, err := service.StartJavaOsgiRun(id); err == nil || !strings.Contains(err.Error(), "target platform") {
		t.Fatalf("run without target = %v", err)
	}
	// Unknown application file.
	if _, err := service.SetJavaOsgiTarget(id, jcovOsgiTarget(t, true)); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartJavaOsgiApp(id, "missing.product"); err == nil {
		t.Fatal("missing app file must fail")
	}
	// Run the framework with a sleeping fake JVM.
	t.Setenv("JCOV_FAKE_JAVA_MODE", "sleep")
	result, err := service.StartJavaOsgiRun(id)
	if err != nil {
		t.Fatal(err)
	}
	if result.Execution.ID == "" || result.Problems == nil {
		t.Fatalf("run result = %+v", result)
	}
	_ = service.StopRun(string(result.Execution.ID))
}

func TestJavaOsgiExportImportAndRemovePlugins(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	jcovWriteBundle(t, root, "com.acme.app")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.ExportJavaOsgiBundles(id, t.TempDir(), false); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted export = %v", err)
	}
	if _, err := service.ImportJavaOsgiPlugins(id, []string{t.TempDir()}); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted import = %v", err)
	}
	if _, err := service.RemoveJavaOsgiPlugin(id, "x"); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted remove = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if err := service.SetJavaJDK(id, jcovJDK(t, "1.8.0_999")); err != nil {
		t.Fatal(err)
	}

	// Export validation and missing target / compiled output.
	if _, err := service.ExportJavaOsgiBundles(id, "", false); err == nil || !strings.Contains(err.Error(), "choose an export folder") {
		t.Fatalf("empty export dest = %v", err)
	}
	if _, err := service.ExportJavaOsgiBundles(id, "relative-dir", false); err == nil || !strings.Contains(err.Error(), "choose an export folder") {
		t.Fatalf("relative export dest = %v", err)
	}
	target := jcovOsgiTarget(t, false)
	if _, err := service.SetJavaOsgiTarget(id, target); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ExportJavaOsgiBundles(id, t.TempDir(), false); err == nil || !strings.Contains(err.Error(), "nothing to export") {
		t.Fatalf("uncompiled export = %v", err)
	}
	// Compile output (bin dir) and export for real; publish fails because the target has no p2 publisher.
	jcovWrite(t, root, "com.acme.app/bin/app.txt", "compiled")
	exportDir := t.TempDir()
	exported, err := service.ExportJavaOsgiBundles(id, exportDir, false)
	if err != nil || exported.Export == nil || len(exported.Export.Bundles) != 1 {
		t.Fatalf("export = %+v, %v", exported, err)
	}
	published, err := service.ExportJavaOsgiBundles(id, exportDir, true)
	if err == nil || published.Export == nil || !strings.Contains(err.Error(), "p2 publisher") && !strings.Contains(err.Error(), "launcher") {
		t.Fatalf("publish export = %+v, %v", published, err)
	}

	// Import validation and concurrency guard.
	if _, err := service.ImportJavaOsgiPlugins(id, nil); err == nil || !strings.Contains(err.Error(), "choose at least one") {
		t.Fatalf("empty import = %v", err)
	}
	osgiImports.Store(id, context.CancelFunc(func() {}))
	if _, err := service.ImportJavaOsgiPlugins(id, []string{t.TempDir()}); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("concurrent import = %v", err)
	}
	osgiImports.Delete(id)
	// CancelJavaOsgiImport cancels the stored request, and is a no-op without one.
	cancelCtx, cancelNow := context.WithCancel(context.Background())
	osgiImports.Store(id, context.CancelFunc(cancelNow))
	service.CancelJavaOsgiImport(id)
	if cancelCtx.Err() == nil {
		t.Fatal("cancel did not reach the running import")
	}
	osgiImports.Delete(id)
	service.CancelJavaOsgiImport(id)

	// Import a real plug-in project from outside the workspace, then import it again (skipped) and remove it.
	source := t.TempDir()
	jcovWriteBundle(t, source, "com.acme.imported")
	sourceDir := filepath.Join(source, "com.acme.imported")
	result, err := service.ImportJavaOsgiPlugins(id, []string{sourceDir})
	if err != nil || len(result.Imported) != 1 || result.Report == nil {
		t.Fatalf("import = %+v, %v", result, err)
	}
	again, err := service.ImportJavaOsgiPlugins(id, []string{sourceDir})
	if err != nil || len(again.Imported) != 0 || len(again.Skipped) != 1 || again.Report != nil {
		t.Fatalf("import again = %+v, %v", again, err)
	}
	if _, err := service.RemoveJavaOsgiPlugin(id, "../outside"); err == nil {
		t.Fatal("unsafe plugin name must be refused")
	}
	if _, err := service.RemoveJavaOsgiPlugin(id, "does-not-exist"); err == nil {
		t.Fatal("missing plugin must be refused")
	}
	report, err := service.RemoveJavaOsgiPlugin(id, "com.acme.imported")
	if err != nil || report == nil {
		t.Fatalf("remove plugin = %+v, %v", report, err)
	}
}

func TestJavaOsgiTargetPreviewP2DownloadAndTycho(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	root := t.TempDir()
	jcovWriteBundle(t, root, "com.acme.app", "Require-Bundle: org.eclipse.ui")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.PreviewJavaOsgiP2(id); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted preview p2 = %v", err)
	}
	if _, err := service.JavaOsgiTychoTarget(id, false); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted tycho = %v", err)
	}
	if _, err := service.ImportJavaOsgiJars(id, nil, false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("unconfirmed loose jar import = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}

	// A folder target is not a .target file: p2 preview and download report it.
	if _, err := service.SetJavaOsgiTarget(id, jcovOsgiTarget(t, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PreviewJavaOsgiP2(id); err == nil || !strings.Contains(err.Error(), ".target") {
		t.Fatalf("p2 preview on folder target = %v", err)
	}
	if _, err := service.DownloadJavaOsgiP2(id, true); err == nil {
		t.Fatal("p2 download without a .target file must fail")
	}

	// Already downloading and cancellation.
	downloadCtx, downloadCancel := context.WithCancel(context.Background())
	osgiDownloads.Store(id, context.CancelFunc(downloadCancel))
	if _, err := service.DownloadJavaOsgiP2(id, true); err == nil || !strings.Contains(err.Error(), "already downloading") {
		t.Fatalf("concurrent p2 download = %v", err)
	}
	service.CancelJavaOsgiP2(id)
	if downloadCtx.Err() == nil {
		t.Fatal("cancel did not reach the running p2 download")
	}
	osgiDownloads.Delete(id)
	service.CancelJavaOsgiP2(id)

	// Tycho target: no pom, bad pom, and no p2 repository.
	if _, err := service.JavaOsgiTychoTarget(id, false); err == nil || !strings.Contains(err.Error(), "no pom.xml") {
		t.Fatalf("tycho without pom = %v", err)
	}
	jcovWrite(t, root, "pom.xml", "<project><broken")
	if _, err := service.JavaOsgiTychoTarget(id, false); err == nil {
		t.Fatal("malformed pom must fail")
	}
	jcovWrite(t, root, "pom.xml", `<project><repositories><repository><id>maven</id><layout>default</layout><url>https://example.invalid/repo</url></repository></repositories></project>`)
	if _, err := service.JavaOsgiTychoTarget(id, false); err == nil || !strings.Contains(err.Error(), "no p2 repository") {
		t.Fatalf("tycho without p2 = %v", err)
	}
	jcovWrite(t, root, "pom.xml", `<project><repositories><repository><id>p2</id><layout>p2</layout><url>https://example.invalid/p2</url></repository></repositories></project>`)
	preview, err := service.JavaOsgiTychoTarget(id, false)
	if err != nil || len(preview.Repositories) != 1 || preview.TargetPath != "" {
		t.Fatalf("tycho preview = %+v, %v", preview, err)
	}
	created, err := service.JavaOsgiTychoTarget(id, true)
	if err != nil || created.TargetPath == "" || created.Report == nil {
		t.Fatalf("tycho create = %+v, %v", created, err)
	}
	// The generated .target makes the p2 preview available without network access.
	p2, err := service.PreviewJavaOsgiP2(id)
	if err != nil || len(p2.Repositories) != 1 || p2.Repositories[0] != "https://example.invalid/p2" {
		t.Fatalf("p2 preview = %+v, %v", p2, err)
	}
	// Reindex and explorer refresh work on the generated target.
	if _, err := service.ReindexJavaOsgiTarget(id); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RefreshJavaOsgiExplorer(id); err != nil {
		t.Fatal(err)
	}
	// Publish without a p2 target fails cleanly.
	if _, err := service.ExportJavaOsgiBundles(id, t.TempDir(), false); err == nil || !strings.Contains(err.Error(), "nothing to export") {
		t.Fatalf("export with uncompiled bundles = %v", err)
	}
}
