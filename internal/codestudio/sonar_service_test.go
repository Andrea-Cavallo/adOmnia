package codestudio

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// writeFakeScript scrive uno script eseguibile: .bat su Windows, sh altrove.
func writeFakeScript(t *testing.T, dir, name, batBody, shBody string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		path := filepath.Join(dir, name+".bat")
		if err := os.WriteFile(path, []byte("@echo off\r\n"+strings.ReplaceAll(batBody, "\n", "\r\n")), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+shBody), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func fakeSonarServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/issues/search":
			_, _ = w.Write([]byte(`{"paging":{"pageSize":500,"total":2},"issues":[
				{"key":"k1","rule":"go:S1","severity":"MAJOR","type":"BUG","component":"p:main.go","line":3,"message":"one"},
				{"key":"k2","rule":"go:S2","component":"p:a.go","line":1,"message":"two","impacts":[{"softwareQuality":"MAINTAINABILITY","severity":"LOW"},{"softwareQuality":"SECURITY","severity":"HIGH"}]}]}`))
		case "/api/ce/task":
			_, _ = w.Write([]byte(`{"task":{"status":"SUCCESS"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestSonarServiceScanFetchAndBaseline(t *testing.T) {
	server := fakeSonarServer(t)
	root := t.TempDir()
	service, id := openSweepSession(t, root, true)

	bin := t.TempDir()
	// Il finto scanner risponde a --version e, in scansione, scrive il report-task come quello vero.
	scanner := writeFakeScript(t, bin, "sonar-scanner",
		"if \"%1\"==\"--version\" (echo SonarScanner 5.0.1\n exit /b 0)\nmkdir .scannerwork 2>nul\necho ceTaskId=T1> .scannerwork\\report-task.txt\necho ANALYSIS SUCCESSFUL\n",
		"if [ \"$1\" = \"--version\" ]; then echo SonarScanner 5.0.1; exit 0; fi\nmkdir -p .scannerwork\necho ceTaskId=T1 > .scannerwork/report-task.txt\necho ANALYSIS SUCCESSFUL\n")
	if err := service.ConfigureSonarScanner(id, scanner); err != nil {
		t.Fatal(err)
	}
	info, err := service.DetectSonarScanner(id)
	if err != nil || !info.Available || info.Version != "5.0.1" {
		t.Fatalf("scanner configurato: %+v %v", info, err)
	}
	if err := service.ConfigureSonarScanner(id, bin); err == nil {
		t.Fatal("una cartella non è un eseguibile")
	}
	if err := service.ConfigureSonarScanner("missing", ""); err == nil {
		t.Fatal("sessione sconosciuta")
	}

	// Configurazione disabilitata: scansione e fetch rifiutati.
	if _, err := service.RunSonarScan(context.Background(), id, "tok"); err == nil {
		t.Fatal("SonarQube non abilitato")
	}
	if _, err := service.FetchSonarIssues(context.Background(), id, "tok"); err == nil {
		t.Fatal("SonarQube non abilitato")
	}
	if _, err := service.SaveSonarConfig(id, SonarConfig{Enabled: true, ServerURL: server.URL + "/", ProjectKey: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RunSonarScan(context.Background(), id, ""); err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("senza token: %v", err)
	}
	if _, err := service.FetchSonarIssues(context.Background(), id, ""); err == nil {
		t.Fatal("senza token")
	}
	if _, err := service.SaveSonarBaseline(context.Background(), id, ""); err == nil {
		t.Fatal("senza token")
	}

	result, err := service.RunSonarScan(context.Background(), id, " tok ")
	if err != nil {
		t.Fatal(err)
	}
	if result.IssueCount != 2 || result.Warning != "" || result.BySeverity["MAJOR"] != 1 || result.ByType["SECURITY"] != 1 || !strings.Contains(result.Output, "ANALYSIS SUCCESSFUL") {
		t.Fatalf("risultato della scansione: %+v", result)
	}
	config, err := service.SonarConfigFor(id)
	if err != nil || !config.HasToken {
		t.Fatalf("il token resta in memoria: %+v %v", config, err)
	}

	count, err := service.SaveSonarBaseline(context.Background(), id, "")
	if err != nil || count != 2 {
		t.Fatalf("baseline: %d %v", count, err)
	}
	fetched, err := service.FetchSonarIssues(context.Background(), id, "")
	if err != nil || fetched.IssueCount != 0 || fetched.Baselined != 2 {
		t.Fatalf("con la baseline gli issue noti spariscono: %+v %v", fetched, err)
	}
	if err := service.ClearSonarBaseline(id); err != nil {
		t.Fatal(err)
	}
	if err := service.ClearSonarBaseline(id); err != nil {
		t.Fatalf("rimuovere una baseline assente non è un errore: %v", err)
	}
	fetched, err = service.FetchSonarIssues(context.Background(), id, "")
	if err != nil || fetched.IssueCount != 2 {
		t.Fatalf("senza baseline tornano tutti: %+v %v", fetched, err)
	}

	if err := service.SetSonarToken(id, ""); err != nil {
		t.Fatal(err)
	}
	if config, _ := service.SonarConfigFor(id); config.HasToken {
		t.Fatal("un token vuoto cancella quello salvato")
	}
	for name, call := range map[string]func() error{
		"token":    func() error { return service.SetSonarToken("missing", "x") },
		"config":   func() error { _, err := service.SonarConfigFor("missing"); return err },
		"scan":     func() error { _, err := service.RunSonarScan(context.Background(), "missing", "x"); return err },
		"fetch":    func() error { _, err := service.FetchSonarIssues(context.Background(), "missing", "x"); return err },
		"baseline": func() error { _, err := service.SaveSonarBaseline(context.Background(), "missing", "x"); return err },
		"clear":    func() error { return service.ClearSonarBaseline("missing") },
	} {
		if err := call(); err == nil {
			t.Errorf("%s: sessione sconosciuta", name)
		}
	}
}

func TestSonarServiceScannerFailureAndUntrusted(t *testing.T) {
	server := fakeSonarServer(t)
	service, id := openSweepSession(t, t.TempDir(), true)
	bin := t.TempDir()
	scanner := writeFakeScript(t, bin, "sonar-scanner",
		"if \"%1\"==\"--version\" (echo 5.0\n exit /b 0)\necho first\necho ERROR: boom\nexit /b 2\n",
		"if [ \"$1\" = \"--version\" ]; then echo 5.0; exit 0; fi\necho first\necho ERROR: boom\nexit 2\n")
	if err := service.ConfigureSonarScanner(id, scanner); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SaveSonarConfig(id, SonarConfig{Enabled: true, ServerURL: server.URL, ProjectKey: "p", Exclusions: "vendor/**"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RunSonarScan(context.Background(), id, "tok"); err == nil || !strings.Contains(err.Error(), "ERROR: boom") {
		t.Fatalf("l'errore riporta l'ultima riga dello scanner: %v", err)
	}

	untrusted, other := openSweepSession(t, t.TempDir(), false)
	if _, err := untrusted.FetchSonarIssues(context.Background(), other, "tok"); err == nil {
		t.Fatal("senza fiducia non si contatta il server")
	}
	if _, err := untrusted.SaveSonarBaseline(context.Background(), other, "tok"); err == nil {
		t.Fatal("senza fiducia non si contatta il server")
	}
}

func TestSonarTextHelpers(t *testing.T) {
	if got := tailString("abcdef", 3); got != "def" {
		t.Fatalf("tail: %q", got)
	}
	if got := tailString("ab", 3); got != "ab" {
		t.Fatalf("tail corto: %q", got)
	}
	if got := lastNonEmptyLine("a\nb\n\n  "); got != "b" {
		t.Fatalf("ultima riga: %q", got)
	}
	if got := lastNonEmptyLine("   "); got == "" {
		t.Fatal("senza righe c'è un messaggio di ripiego")
	}
	if got := firstLine("a\nb"); got != "a" {
		t.Fatalf("prima riga: %q", got)
	}
	if got := firstLine("solo"); got != "solo" {
		t.Fatalf("riga unica: %q", got)
	}
}
