package oassync

import (
	jsonv1 "encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func collectionSourceFixture(t *testing.T) collectionfs.Collection {
	t.Helper()
	requestNode := func(id, name, method, path string) collectionfs.Node {
		raw, err := jsonv1.Marshal(requestcontract.Request{ID: id, Name: name, Type: "request", Method: method, URL: "{{baseUrl}}/pets", OpenAPIPath: path})
		if err != nil {
			t.Fatal(err)
		}
		return collectionfs.Node{ID: id, Name: name, Type: "request", Raw: raw}
	}
	return collectionfs.Collection{
		ID:   "collection-1",
		Name: "Pets",
		Children: []collectionfs.Node{
			requestNode("linked", "List pets", "GET", "/pets"),
			requestNode("orphan", "Orphan", "GET", ""),
			requestNode("missing", "Missing operation", "POST", "/missing"),
			{ID: "folder", Name: "Folder", Type: "folder", Children: []collectionfs.Node{requestNode("nested", "Nested", "GET", "/pets")}},
		},
	}
}

func TestMapCollectionSourceAndFindUnlinkedRequests(t *testing.T) {
	collection := collectionSourceFixture(t)
	request, err := MapCollectionSource(collection, t.TempDir(), filepath.Join(t.TempDir(), "Pets"), Source{Kind: SourceKindFile, Location: "openapi.yaml"})
	if err != nil {
		t.Fatalf("MapCollectionSource: %v", err)
	}
	if request.Collection != "Pets" || request.Source.Kind != SourceKindFile {
		t.Fatalf("request = %+v", request)
	}
	current, err := ParseSpec(driftTestSpec(t, "same", false))
	if err != nil {
		t.Fatal(err)
	}
	unlinked, err := UnlinkedCollectionRequests(collection, current)
	if err != nil {
		t.Fatalf("UnlinkedCollectionRequests: %v", err)
	}
	if want := []string{"Missing operation", "Orphan"}; !reflect.DeepEqual(unlinked, want) {
		t.Fatalf("unlinked = %v, want %v", unlinked, want)
	}
}

func TestCheckCollectionDriftFetchesOnceAndAddsRequestLinks(t *testing.T) {
	root := t.TempDir()
	collectionDir := filepath.Join(root, "Pets")
	base := driftTestSpec(t, "same", false)
	if err := WriteLastAppliedSpec(collectionDir, base); err != nil {
		t.Fatal(err)
	}
	var fetches atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetches.Add(1)
		_, _ = w.Write([]byte(base))
	}))
	defer server.Close()
	collection := collectionSourceFixture(t)
	request, err := MapCollectionSource(collection, root, collectionDir, Source{Kind: SourceKindURL, Location: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	diff, err := CheckCollectionDrift(t.Context(), request, collection, FetchOptions{})
	if err != nil {
		t.Fatalf("CheckCollectionDrift: %v", err)
	}
	if fetches.Load() != 1 {
		t.Fatalf("fetches = %d, want 1", fetches.Load())
	}
	if !diff.InSync || !reflect.DeepEqual(diff.Unlinked, []string{"Missing operation", "Orphan"}) {
		t.Fatalf("diff = %+v", diff)
	}
}
