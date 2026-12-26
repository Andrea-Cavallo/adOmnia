package remotessh

import (
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

func TestParseLoginEnvironment(t *testing.T) {
	output := "motd PATH=/wrong\n" + loginEnvMark + "\nPATH=/usr/local/go/bin:/usr/bin\nGOPATH=/srv/go\nSECRET=x\nnoise\n" + loginEnvMark + "\nPATH=/late\n"
	got := parseLoginEnvironment(output)
	if len(got) != 2 || got["PATH"] != "/usr/local/go/bin:/usr/bin" || got["GOPATH"] != "/srv/go" {
		t.Fatalf("got %v", got)
	}
	if got := parseLoginEnvironment("PATH=/never/marked\n"); len(got) != 0 {
		t.Fatalf("unmarked output accepted: %v", got)
	}
}

func TestDescribeMissingTool(t *testing.T) {
	got := describe(ServerTool{Name: "go", Error: "testo", Searched: []string{"/usr/bin", "", "/usr/bin", "/bin"}}, "")
	if got.Error != "go is not installed on the server." || !slices.Equal(got.Searched, []string{"/usr/bin", "/bin"}) {
		t.Fatalf("missing = %+v", got)
	}
	got = describe(ServerTool{Name: "dlv", Searched: []string{"/usr/bin"}}, "/nope/dlv")
	if !strings.Contains(got.Error, "/nope/dlv does not exist") || !slices.Equal(got.Searched, []string{"/nope/dlv"}) {
		t.Fatalf("override = %+v", got)
	}
}

func TestServerToolsNeedTrustAndKeepABrokenOverride(t *testing.T) {
	t.Setenv("SHELL", "")
	t.Setenv("PATH", t.TempDir())
	service := codestudio.NewService(&MemoryStore{}, nil)
	defer service.Shutdown()
	session, err := service.OpenProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, tools := string(session.ID), &toolbox{service: service}
	if _, err := tools.DetectServerTools(t.Context(), id); err == nil || !strings.Contains(err.Error(), "trust") {
		t.Fatalf("untrusted detection: %v", err)
	}
	if err := tools.ConfigureServerTools(id, map[string]string{}); err == nil {
		t.Fatal("untrusted configuration accepted")
	}
	if _, err := tools.SetToolAuthorization(t.Context(), id, true); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []map[string]string{{"rm": "/bin/rm"}, {"go": "bin/go"}, {"git": t.TempDir()}} {
		if err := tools.ConfigureServerTools(id, bad); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	gone := t.TempDir() + "/go"
	if err := tools.ConfigureServerTools(id, map[string]string{"go": gone}); err != nil {
		t.Fatal(err)
	}
	found, err := tools.DetectServerTools(t.Context(), id)
	if err != nil || len(found.Tools) != len(ToolNames) {
		t.Fatalf("tools = %+v %v", found, err)
	}
	for i, tool := range found.Tools {
		if tool.Name != ToolNames[i] || tool.Available || tool.Error == "" {
			t.Fatalf("tool = %+v", tool)
		}
	}
	if found.Tools[0].Override != gone || !strings.Contains(found.Tools[0].Error, "does not exist") {
		t.Fatalf("go = %+v", found.Tools[0])
	}
}
