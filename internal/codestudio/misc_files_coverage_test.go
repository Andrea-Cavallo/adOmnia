package codestudio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/netpolicy"
)

func TestMiscCoverageLintBaseline(t *testing.T) {
	root := t.TempDir()
	issue := lintIssue{path: filepath.Join(root, "main.go"), source: "vet", message: "unused"}
	key := baselineKey(root, issue)
	if key.File != "main.go" || key.Source != "vet" || key.Message != "unused" {
		t.Fatalf("baselineKey = %+v", key)
	}
	// Missing baseline leaves issues untouched.
	kept, hidden := applyLintBaseline(root, []lintIssue{issue})
	if len(kept) != 1 || hidden != 0 {
		t.Fatalf("missing baseline = %d %d", len(kept), hidden)
	}
	// Invalid baseline leaves issues untouched.
	path := filepath.Join(root, filepath.FromSlash(lintBaselineFile))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	kept, hidden = applyLintBaseline(root, []lintIssue{issue})
	if len(kept) != 1 || hidden != 0 {
		t.Fatalf("invalid baseline = %d %d", len(kept), hidden)
	}
	// Valid baseline hides only the recorded count.
	baseline := `{"format":"adomnia-lint-baseline","version":1,"issues":[{"file":"main.go","source":"vet","message":"unused","count":1}]}`
	if err := os.WriteFile(path, []byte(baseline), 0o644); err != nil {
		t.Fatal(err)
	}
	kept, hidden = applyLintBaseline(root, []lintIssue{issue, issue})
	if len(kept) != 1 || hidden != 1 {
		t.Fatalf("counted baseline = %d %d", len(kept), hidden)
	}
	// Count defaults to one when zero or negative.
	baseline = `{"issues":[{"file":"main.go","source":"vet","message":"unused","count":0}]}`
	if err := os.WriteFile(path, []byte(baseline), 0o644); err != nil {
		t.Fatal(err)
	}
	kept, hidden = applyLintBaseline(root, []lintIssue{issue, issue})
	if len(kept) != 1 || hidden != 1 {
		t.Fatalf("zero count baseline = %d %d", len(kept), hidden)
	}

	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if err := service.ClearLintBaseline("missing"); err == nil {
		t.Fatal("ClearLintBaseline accepted unknown session")
	}
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.SaveLintBaseline(context.Background(), id); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted SaveLintBaseline = %v", err)
	}
	if _, err := service.SaveLintBaseline(context.Background(), "missing"); err == nil {
		t.Fatal("SaveLintBaseline accepted unknown session")
	}
	if err := service.ClearLintBaseline(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("ClearLintBaseline did not remove file: %v", err)
	}
	// Missing baseline clears cleanly.
	if err := service.ClearLintBaseline(id); err != nil {
		t.Fatal(err)
	}
}

func TestMiscCoveragePrivateModules(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if got := service.GoAuthWithGitCredentials(); !strings.HasPrefix(got, "netrc;git ") {
		t.Fatalf("GoAuthWithGitCredentials = %q", got)
	}
	for _, host := range []string{"", "localhost", "not a host", "-bad.com"} {
		if host == "" || strings.Contains(host, " ") || strings.HasPrefix(host, "-") {
			if _, err := validCredentialHost(host); err == nil {
				t.Fatalf("validCredentialHost accepted %q", host)
			}
		}
	}
	if host, err := validCredentialHost(" GITHUB.COM "); err != nil || host != "github.com" {
		t.Fatalf("validCredentialHost = %q, %v", host, err)
	}
	if host, err := validCredentialHost("localhost:8080"); err != nil || host != "localhost:8080" {
		t.Fatalf("validCredentialHost localhost = %q, %v", host, err)
	}
	if _, err := service.PrivateRepoCredentialStatus("invalid host"); err == nil {
		t.Fatal("PrivateRepoCredentialStatus accepted bad host")
	}
	if _, err := service.SavePrivateRepoCredential("invalid host", "u", "t"); err == nil {
		t.Fatal("SavePrivateRepoCredential accepted bad host")
	}
	if _, err := service.SavePrivateRepoCredential("github.com", "", "t"); err == nil {
		t.Fatal("SavePrivateRepoCredential accepted empty username")
	}
	if _, err := service.SavePrivateRepoCredential("github.com", "u", ""); err == nil {
		t.Fatal("SavePrivateRepoCredential accepted empty token")
	}
	if _, err := service.SavePrivateRepoCredential("github.com", "u\nx", "t"); err == nil || !strings.Contains(err.Error(), "invalid characters") {
		t.Fatalf("SavePrivateRepoCredential newline = %v", err)
	}
	if err := service.RemovePrivateRepoCredential("invalid host"); err == nil {
		t.Fatal("RemovePrivateRepoCredential accepted bad host")
	}
	values := parseCredentialOutput("username=me\r\npassword=secret\r\nmalformed\r\n\r\n")
	if values["username"] != "me" || values["password"] != "secret" || len(values) != 2 {
		t.Fatalf("parseCredentialOutput = %v", values)
	}

	moduleDir := t.TempDir()
	writeFixtureFile(t, moduleDir, "go.mod", "module example.com/mod\n\ngo 1.23\n\nrequire (\n\texample.com/direct v1.0.0\n\texample.com/indirect v1.0.0 // indirect\n)\n")
	if got := firstRequiredModule([]GoModule{{Path: moduleDir}}); got != "example.com/direct" {
		t.Fatalf("firstRequiredModule = %q", got)
	}
	if got := firstRequiredModule([]GoModule{{Path: filepath.Join(t.TempDir(), "missing")}}); got != "golang.org/x/mod" {
		t.Fatalf("firstRequiredModule fallback = %q", got)
	}
	invalidModDir := t.TempDir()
	writeFixtureFile(t, invalidModDir, "go.mod", "not a go mod")
	if got := firstRequiredModule([]GoModule{{Path: invalidModDir}}); got != "golang.org/x/mod" {
		t.Fatalf("firstRequiredModule invalid = %q", got)
	}
	if got := firstRequiredModule([]GoModule{{Path: t.TempDir()}}); got != "golang.org/x/mod" {
		t.Fatalf("firstRequiredModule missing go.mod = %q", got)
	}

	if got := registryErrorMessage(netpolicyOfflineErr()); got == "" {
		t.Fatal("offline message empty")
	}
	if got := registryErrorMessage(errString("x509: bad cert")); !strings.Contains(got, "Certificato TLS") {
		t.Fatalf("x509 message = %q", got)
	}
	if got := registryErrorMessage(errString("proxyconnect tcp: refused")); !strings.Contains(got, "Proxy non raggiungibile") {
		t.Fatalf("proxy message = %q", got)
	}
	if got := registryErrorMessage(errString("connection refused")); !strings.Contains(got, "Registry non raggiungibile") {
		t.Fatalf("generic message = %q", got)
	}

	if check := checkModuleRegistry("http://127.0.0.1:1", "bad module path"); check.OK || check.Message == "" {
		t.Fatalf("invalid module check = %+v", check)
	}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/example.com/ok/@v/list":
			_, _ = writer.Write([]byte("v1.0.0\nv1.1.0\n"))
		case "/example.com/missing/@v/list":
			writer.WriteHeader(http.StatusNotFound)
		case "/example.com/fail/@v/list":
			writer.WriteHeader(http.StatusInternalServerError)
		default:
			writer.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	if check := checkModuleRegistry(server.URL, "example.com/ok"); !check.OK || check.Status != 200 || !strings.Contains(check.Message, "2 versioni") {
		t.Fatalf("ok registry = %+v", check)
	}

	miscCoveragePrivateModulesPart2(t, server, service)
}

// miscCoveragePrivateModulesPart2 continues TestMiscCoveragePrivateModules with the same fixtures.
func miscCoveragePrivateModulesPart2(t *testing.T, server *httptest.Server, service *Service) {
	t.Helper()
	if check := checkModuleRegistry(server.URL, "example.com/missing"); !check.OK || check.Status != 404 || !strings.Contains(check.Message, "non serve") {
		t.Fatalf("missing registry = %+v", check)
	}
	if check := checkModuleRegistry(server.URL, "example.com/fail"); check.OK || check.Status != 500 || !strings.Contains(check.Message, "500") {
		t.Fatalf("failing registry = %+v", check)
	}
	// registryGet with malformed URL returns an error; basic auth succeeds against the test server.
	if _, err := registryGet(http.DefaultClient, "://bad", "", ""); err == nil {
		t.Fatal("malformed endpoint accepted")
	}
	if response, err := registryGet(http.DefaultClient, server.URL+"/example.com/ok/@v/list", "u", "p"); err != nil {
		t.Fatalf("registryGet basic auth = %v", err)
	} else {
		_ = response.Body.Close()
	}

	if _, _, ok := gitCredentialFor("://bad"); ok {
		t.Fatal("gitCredentialFor accepted malformed registry")
	}
	if _, _, ok := gitCredentialFor("http://bad host"); ok {
		t.Fatal("gitCredentialFor accepted invalid host")
	}

	root := t.TempDir()
	writeFixtureFile(t, root, "go.mod", "module example.com/app\n\ngo 1.23\n")
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.TestModuleRegistry("missing"); err == nil {
		t.Fatal("TestModuleRegistry accepted unknown session")
	}
	if err := service.toolchain.Configure(SessionID(id), ToolchainConfiguration{Environment: map[string]string{"GOPROXY": "off"}}); err != nil {
		t.Fatal(err)
	}
	check, err := service.TestModuleRegistry(id)
	if err != nil || check.OK || !strings.Contains(check.Message, "GOPROXY") {
		t.Fatalf("TestModuleRegistry off = %+v, %v", check, err)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func netpolicyOfflineErr() error { return netpolicy.ErrOffline }

func TestMiscCoverageFileOperationsEdges(t *testing.T) {
	root := t.TempDir()
	project := Project{RealPath: root, RootPath: root}
	for _, bad := range []string{"", ".", "..", "../outside", filepath.Join(root, "abs.txt"), "a\x00b"} {
		if _, _, err := resolveExistingEntry(project, bad); err == nil {
			t.Fatalf("resolveExistingEntry accepted %q", bad)
		}
	}
	if _, _, err := resolveExistingEntry(project, "missing.txt"); err == nil || !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("missing entry = %v", err)
	}
	manager := NewDocumentManager()
	if err := manager.CreateDirectory(project, "../outside"); err == nil {
		t.Fatal("CreateDirectory accepted escaping path")
	}
	if err := manager.CreateDirectory(project, "nested/dir"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(root, "nested", "dir")); err != nil || !info.IsDir() {
		t.Fatalf("created directory missing: %v", err)
	}
	if err := manager.MovePath(project, "missing", "target"); err == nil {
		t.Fatal("MovePath accepted missing source")
	}
	if err := manager.MovePath(project, "nested", "nested/inner"); err == nil || !strings.Contains(err.Error(), "into itself") {
		t.Fatalf("MovePath folder into itself = %v", err)
	}
	if err := manager.MovePath(project, "nested", "../escape"); err == nil {
		t.Fatal("MovePath accepted escaping destination")
	}
	if err := manager.DuplicatePath(project, "missing", "target"); err == nil {
		t.Fatal("DuplicatePath accepted missing source")
	}
	if err := manager.DuplicatePath(project, "nested", "nested/copy"); err == nil || !strings.Contains(err.Error(), "into itself") {
		t.Fatalf("DuplicatePath folder into itself = %v", err)
	}
	if err := manager.DuplicatePath(project, "nested", "../escape"); err == nil {
		t.Fatal("DuplicatePath accepted escaping destination")
	}
	if err := manager.DeletePath(project, "missing", nil); err == nil {
		t.Fatal("DeletePath accepted missing path")
	}
	writeFixtureFile(t, root, "nested/dir/a.go", "package a\n")
	var kept []string
	if err := manager.DeletePath(project, "nested", func(relativePath, content string) {
		kept = append(kept, relativePath+":"+content)
	}); err != nil {
		t.Fatal(err)
	}
	if len(kept) != 1 || !strings.HasPrefix(kept[0], "nested/dir/a.go:") {
		t.Fatalf("DeletePath kept = %v", kept)
	}
	if _, err := os.Stat(filepath.Join(root, "nested")); !os.IsNotExist(err) {
		t.Fatalf("DeletePath left folder: %v", err)
	}
	if err := manager.RevealPath(project, "missing"); err == nil {
		t.Fatal("RevealPath accepted missing entry")
	}

	if _, ok := moduleImportPath(project, "."); ok {
		t.Fatal("moduleImportPath without go module succeeded")
	}
	if !sameOrChildPath(filepath.Join(root, "a", "b"), filepath.Join(root, "a")) || sameOrChildPath(filepath.Join(root, "ab"), filepath.Join(root, "a")) {
		t.Fatal("sameOrChildPath mismatch")
	}
	if rewrites, err := planMovedPackageImports(project, "file.go", "other", false); err != nil || rewrites != nil {
		t.Fatalf("planMovedPackageImports file = %v, %v", rewrites, err)
	}
}

func TestMiscCoverageFormatToolAndMiscErrors(t *testing.T) {
	service := NewService(&memoryStore{}, nil)
	t.Cleanup(service.Shutdown)
	if _, err := service.formatWithLanguageTool(context.Background(), "missing", "doc"); err == nil {
		t.Fatal("formatWithLanguageTool accepted unknown session")
	}
	root := t.TempDir()
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.formatWithLanguageTool(context.Background(), id, "doc"); err == nil || !strings.Contains(err.Error(), "authorize") {
		t.Fatalf("untrusted format = %v", err)
	}
	if _, err := service.DependencyWhy(id, "example.com/x"); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("untrusted DependencyWhy = %v", err)
	}
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.formatWithLanguageTool(context.Background(), id, "doc"); err == nil || !strings.Contains(err.Error(), "not open") {
		t.Fatalf("format without document = %v", err)
	}
	if isAbsoluteExistingFile("relative.exe") || isAbsoluteExistingFile(filepath.Join(root, "missing")) {
		t.Fatal("isAbsoluteExistingFile accepted invalid path")
	}
	file := filepath.Join(root, "exists.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !isAbsoluteExistingFile(file) {
		t.Fatal("isAbsoluteExistingFile rejected existing file")
	}

	if _, err := service.DependencyWhy("missing", "example.com/x"); err == nil {
		t.Fatal("DependencyWhy accepted unknown session")
	}
	if _, err := service.DependencyWhy(id, "bad module path"); err == nil || !strings.Contains(err.Error(), "invalid module path") {
		t.Fatalf("invalid module DependencyWhy = %v", err)
	}
	t.Setenv("PATH", t.TempDir())
	if err := service.toolchain.Configure(SessionID(id), ToolchainConfiguration{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.DependencyWhy(id, "example.com/x"); err == nil || !strings.Contains(err.Error(), "go is not available") {
		t.Fatalf("DependencyWhy without go = %v", err)
	}
	if _, err := service.MemoryModelAt("missing", "main.go", 1); err == nil {
		t.Fatal("MemoryModelAt accepted unknown session")
	}
}
