package codestudio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestBloodLibrariesAndDefinitionsWithRealToolchain opens a copy of a real Blood project, e.g.
// ADOMNIA_TEST_BLOOD_PROJECT=<tourniquet>, with the installed toolchain and package cache.
func TestBloodLibrariesAndDefinitionsWithRealToolchain(t *testing.T) {
	project := os.Getenv("ADOMNIA_TEST_BLOOD_PROJECT")
	if project == "" {
		t.Skip("set ADOMNIA_TEST_BLOOD_PROJECT to a Blood project with fetched packages")
	}
	root := copyTree(t, project) // before the service: it must stop first
	service := NewService(&memoryStore{}, (&eventRecorder{}).record)
	t.Cleanup(service.Shutdown)
	session, err := service.OpenProject(root)
	if err != nil {
		t.Fatal(err)
	}
	id := string(session.ID)
	if _, err := service.SetToolAuthorization(id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartProvidedLanguageServer(id, "blood"); err != nil {
		t.Fatal(err)
	}

	libraries, err := service.BloodLibraries(id)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, library := range libraries.Libraries {
		names = append(names, library.Name)
		if !library.Available {
			t.Errorf("%s has no source: %s", library.Name, library.Note)
			continue
		}
		source, err := service.BloodLibrarySource(id, library.Name, library.Module)
		if err != nil || !source.Found {
			t.Errorf("%s source = %+v, %v", library.Name, source.Reason, err)
		}
		if entries, err := service.ListExternalDirectory(id, library.Directory); err != nil || len(entries) == 0 {
			t.Errorf("%s cannot be browsed: %v", library.Name, err)
		}
	}
	if got := strings.Join(names, " "); got != "bsqlite fuzzy jsonrpc mcp mcp.stdio std tree_sitter walk watch" {
		t.Errorf("libraries = %s", got)
	}

	for _, item := range []struct{ file, anchor, word, target, content string }{
		{"src/main.blood", "@derive(", "derive", "language.md", "`@derive("},
		{"src/main.blood", "derive(cli.Command", "Command", "cli.Command.blood", "pub trait"},
		{"src/query.blood", "derive(Eq", "Eq", "std.Eq.blood", "trait Eq"},
		{"src/query.blood", "std.Json", "Json", "std.Json.blood", "Json"},
		{"src/query.blood", "derive(Copy", "Copy", "std.Copy.blood", "Copy"},
		{"src/store.blood", "bsqlite.Database", "Database", "database.blood", "struct Database"},
		{"src/server.blood", "mcp.Error", "Error", "error.blood", "struct Error"},
	} {
		opened, err := service.OpenDocument(id, item.file)
		if err != nil {
			t.Fatal(err)
		}
		line, column := positionOf(t, opened.Content, item.anchor, 1)
		column += strings.LastIndex(item.anchor, item.word) + 1
		var locations []EditorLocation
		started := time.Now()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline) && len(locations) == 0; time.Sleep(100 * time.Millisecond) {
			locations, err = service.Locations(t.Context(), id, string(opened.Document.ID), "definition", line, column)
			if err == nil && len(locations) == 0 {
				break
			}
		}
		t.Logf("%s answered in %s", item.anchor, time.Since(started).Round(time.Millisecond))
		if err != nil || len(locations) == 0 || filepath.Base(locations[0].Path) != item.target {
			t.Errorf("%s = %+v, %v", item.anchor, locations, err)
			continue
		}
		document, err := service.OpenExternalDocument(id, locations[0].Path)
		if err != nil {
			t.Errorf("%s does not open: %v", item.anchor, err)
			continue
		}
		lines := strings.Split(document.Content, "\n")
		if !document.Document.ReadOnly || !strings.Contains(document.Content, item.content) || !strings.Contains(lines[locations[0].Range.StartLine-1], item.word) {
			t.Errorf("%s opens %s at line %d: %q", item.anchor, item.target, locations[0].Range.StartLine, lines[locations[0].Range.StartLine-1])
		}
	}
}
