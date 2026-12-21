package collectionresolve

import (
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func TestResolveCovMergeVariablesAndScripts(t *testing.T) {
	collection := collectionfs.Collection{
		ID:   "col",
		Name: "Collection",
		Variables: []requestcontract.Variable{
			{Key: "Token", Value: "a", Enabled: true},
			{Key: "  ", Value: "blank", Enabled: true},
			{Key: "disabled", Value: "no", Enabled: false},
		},
		PreScript:  "collection-pre",
		PostScript: "collection-post",
		Children: []collectionfs.Node{{
			ID:   "folder",
			Name: "Folder",
			Type: "folder",
			Variables: []requestcontract.Variable{
				{Key: "token", Value: "b", Enabled: true},
				{Key: "new", Value: "c", Enabled: true},
				{Key: "", Value: "empty-key", Enabled: true},
			},
			PreScript:  "folder-pre",
			PostScript: "folder-post",
			Children: []collectionfs.Node{requestNode(t, "req", requestcontract.Request{
				ID: "req", Name: "Req", Type: "request", Method: "GET", URL: "https://api.example.test/",
				Scripts: requestcontract.Scripts{Pre: "request-pre", Post: "request-post"},
			})},
		}},
	}
	resolved, ok, err := ResolveEffectiveRequest(collection, "req")
	if err != nil || !ok {
		t.Fatalf("resolve: ok=%v err=%v", ok, err)
	}
	if resolved.Vars["token"] != "b" || resolved.Vars["new"] != "c" {
		t.Fatalf("vars = %#v", resolved.Vars)
	}
	if _, exists := resolved.Vars["disabled"]; exists {
		t.Fatalf("disabled variable leaked: %#v", resolved.Vars)
	}
	if _, exists := resolved.Vars[""]; exists {
		t.Fatalf("invalid variable key leaked: %#v", resolved.Vars)
	}
	if resolved.Request.Scripts.Pre != "collection-pre\nfolder-pre\nrequest-pre" {
		t.Fatalf("pre = %q", resolved.Request.Scripts.Pre)
	}
	if resolved.Request.Scripts.Post != "collection-post\nfolder-post\nrequest-post" {
		t.Fatalf("post = %q", resolved.Request.Scripts.Post)
	}
	if len(resolved.FolderPath) != 2 || resolved.FolderPath[0] != "Folder" || resolved.FolderPath[1] != "folder" {
		t.Fatalf("folder path = %#v", resolved.FolderPath)
	}
	// Unknown request id returns not found without error.
	if _, ok, err := ResolveEffectiveRequest(collection, "missing"); err != nil || ok {
		t.Fatalf("missing request: ok=%v err=%v", ok, err)
	}
}

func TestResolveCovScriptsNoneAndErrors(t *testing.T) {
	collection := collectionfs.Collection{
		ID: "col", Name: "Collection",
		PreScript: "scope-pre",
		Children: []collectionfs.Node{
			requestNode(t, "req", requestcontract.Request{
				ID: "req", Name: "Req", Type: "request", Method: "GET", URL: "https://api.example.test/",
				Inheritance: requestcontract.InheritancePolicy{Scripts: "none"},
				Scripts:     requestcontract.Scripts{Pre: "own-pre"},
			}),
			{ID: "bad", Name: "Bad", Type: "request", Raw: []byte(`{not json`)},
		},
	}
	if _, err := ResolveRequests(collection); err == nil || !strings.Contains(err.Error(), "decode request bad") {
		t.Fatalf("decode error = %v", err)
	}

	// A request node with no payload must fail with a clear error.
	empty := collectionfs.Collection{Children: []collectionfs.Node{{ID: "empty", Type: "request"}}}
	if _, err := ResolveRequests(empty); err == nil || !strings.Contains(err.Error(), "has no payload") {
		t.Fatalf("no payload error = %v", err)
	}

	// Request with scripts=none drops inherited and its own scripts.
	requests, err := ResolveRequests(collectionfs.Collection{
		PreScript: "scope-pre",
		Children: []collectionfs.Node{requestNode(t, "r", requestcontract.Request{
			ID: "r", Name: "R", Type: "request", Method: "GET", URL: "https://x/",
			Inheritance: requestcontract.InheritancePolicy{Scripts: "none"},
			Scripts:     requestcontract.Scripts{Pre: "own"},
		})},
	})
	if err != nil || len(requests) != 1 || requests[0].Request.Scripts.Pre != "" || requests[0].Request.Scripts.Post != "" {
		t.Fatalf("scripts none: %+v err=%v", requests, err)
	}

	// appendScript on empty parent returns child unchanged.
	if got := appendScript("   ", "child"); got != "child" {
		t.Fatalf("appendScript blank parent = %q", got)
	}
	// variablesMap skips disabled and blanks.
	if vars := variablesMap([]requestcontract.Variable{{Key: "a", Value: "1", Enabled: true}, {Key: " ", Value: "2", Enabled: true}, {Key: "b", Value: "3"}}); len(vars) != 1 || vars["a"] != "1" {
		t.Fatalf("variablesMap = %v", vars)
	}
}
