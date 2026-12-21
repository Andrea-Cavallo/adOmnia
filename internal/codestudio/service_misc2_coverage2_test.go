package codestudio

import (
	"strings"
	"testing"
)

//nolint:gocyclo // linear list of independent assertions
func TestCsc2OsgiCenterAndServerGuards(t *testing.T) {
	root := t.TempDir()
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	service.toolsRoot = t.TempDir()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)

	if _, err := service.JavaOsgiExplorer("missing"); err == nil {
		t.Fatal("JavaOsgiExplorer missing session")
	}
	if _, err := service.RefreshJavaOsgiExplorer("missing"); err == nil {
		t.Fatal("RefreshJavaOsgiExplorer missing session")
	}
	if _, err := service.RefreshJavaOsgiExplorer(id); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("refresh untrusted = %v", err)
	}
	if _, err := service.JavaOsgiSearch("missing", "q", 10); err == nil {
		t.Fatal("JavaOsgiSearch missing session")
	}
	if _, err := service.JavaOsgiBundleDetail("missing", "b", 1); err == nil {
		t.Fatal("JavaOsgiBundleDetail missing session")
	}
	if _, err := service.JavaOsgiImpact("missing", "b"); err == nil {
		t.Fatal("JavaOsgiImpact missing session")
	}
	if _, err := service.JavaOsgiLookupDependency("missing", "pkg"); err == nil {
		t.Fatal("JavaOsgiLookupDependency missing session")
	}
	if _, err := service.JavaOsgiImpactForClass("missing", "cls"); err == nil {
		t.Fatal("JavaOsgiImpactForClass missing session")
	}
	if _, err := service.JavaOsgiFocusedGraph("missing", "b", 1); err == nil {
		t.Fatal("JavaOsgiFocusedGraph missing session")
	}
	if _, err := service.CompareJavaOsgiTarget("missing", ""); err == nil {
		t.Fatal("CompareJavaOsgiTarget missing session")
	}
	if _, err := service.ImportJavaOsgiJars("missing", nil, false); err == nil || !strings.Contains(err.Error(), "confirmation") {
		t.Fatalf("import unconfirmed = %v", err)
	}
	if _, err := service.ImportJavaOsgiJars("missing", nil, true); err == nil {
		t.Fatal("import missing session")
	}

	if _, err := service.serverProvider("no-such-language"); err == nil || !strings.Contains(err.Error(), "unknown language") {
		t.Fatalf("unknown provider = %v", err)
	}
	noServer := ""
	for _, language := range service.GetCapabilities().Languages {
		if _, err := service.serverProvider(language.ID); err != nil && strings.Contains(err.Error(), "no managed language server") {
			noServer = language.ID
			break
		}
	}
	if _, err := service.ProvidedLanguageServers("missing"); err == nil {
		t.Fatal("ProvidedLanguageServers missing session")
	}
	if _, err := service.StartProvidedLanguageServer("missing", "typescript"); err == nil {
		t.Fatal("StartProvidedLanguageServer missing session")
	}
	if _, err := service.StartProvidedLanguageServer(id, "typescript"); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("start untrusted = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if noServer != "" {
		if _, err := service.StartProvidedLanguageServer(id, noServer); err == nil || !strings.Contains(err.Error(), "no managed language server") {
			t.Fatalf("start language without server = %v", err)
		}
	}
	if err := service.StopProvidedLanguageServer("missing", "typescript"); err == nil {
		t.Fatal("StopProvidedLanguageServer missing session")
	}
	if _, err := service.ProvidedLanguageServerStatus("missing", "typescript"); err == nil {
		t.Fatal("ProvidedLanguageServerStatus missing session")
	}
	if _, err := service.PreviewServerInstall("missing", "typescript"); err == nil {
		t.Fatal("PreviewServerInstall missing session")
	}
	if noServer != "" {
		if _, err := service.PreviewServerInstall(id, noServer); err == nil || !strings.Contains(err.Error(), "no managed language server") {
			t.Fatalf("preview language without server = %v", err)
		}
	}
	if _, err := service.InstallProvidedLanguageServer("missing", "typescript", true); err == nil {
		t.Fatal("InstallProvidedLanguageServer missing session")
	}
	if noServer != "" {
		if _, err := service.InstallProvidedLanguageServer(id, noServer, true); err == nil || !strings.Contains(err.Error(), "no managed language server") {
			t.Fatalf("install language without server = %v", err)
		}
	}
	if err := service.StopProvidedLanguageServer(id, "typescript"); err != nil {
		t.Fatalf("stop server = %v", err)
	}
	if _, err := service.ProvidedLanguageServerStatus(id, "typescript"); err != nil {
		t.Fatalf("status server = %v", err)
	}
	if servers, err := service.ProvidedLanguageServers(id); err != nil || len(servers) == 0 {
		t.Fatalf("provided servers = %+v, %v", servers, err)
	}
}
