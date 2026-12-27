package main

import (
	"context"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/agentmode"
	"github.com/Andrea-Cavallo/adOmnia/internal/aipolicy"
	"github.com/Andrea-Cavallo/adOmnia/internal/collectionresolve"
	"github.com/Andrea-Cavallo/adOmnia/internal/collectionsstore"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func openMainTestStorage(t *testing.T) {
	t.Helper()
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
}

// testCollectionsJSON mirrors the frontend collection shape persisted in the
// collections workspace payload (frontend/src/lib/types.ts).
const testCollectionsJSON = `[
  {
    "id": "coll-1",
    "name": "API",
    "color": "#3b82f6",
    "children": [
      {
        "id": "req-1",
        "name": "Health",
        "type": "request",
        "method": "GET",
        "url": "https://api.example.com/health",
        "params": [],
        "headers": [],
        "bodies": [{"id": "b1", "name": "Body", "type": "none", "raw": "", "lang": "json", "form": []}],
        "activeBodyIdx": 0
      },
      {
        "id": "fold-1",
        "name": "Admin",
        "type": "folder",
        "children": [
          {
            "id": "req-2",
            "name": "Users",
            "type": "request",
            "method": "POST",
            "url": "https://api.example.com/users",
            "params": [],
            "headers": [{"key": "X-Test", "value": "1", "enabled": true}],
            "bodies": [],
            "activeBodyIdx": 0
          }
        ]
      }
    ]
  },
  {"id": "coll-ws", "name": "Sockets", "scope": "websocket", "children": []}
]`

const testEnvironmentsJSON = `{
  "environments": [
    {
      "id": "env-1",
      "name": "Dev",
      "variables": [
        {"id": "v1", "key": "baseUrl", "value": "https://api.example.com", "enabled": true},
        {"id": "v2", "key": "token", "value": "literal-secret", "enabled": true, "type": "secret"},
        {"id": "v3", "key": "off", "value": "disabled", "enabled": false}
      ]
    }
  ],
  "activeEnvId": "env-1"
}`

func seedMainTestWorkspace(t *testing.T) {
	t.Helper()
	openMainTestStorage(t)
	if err := storage.Put("environments", "all", []byte(testEnvironmentsJSON)); err != nil {
		t.Fatalf("seed environments: %v", err)
	}
	indexJSON := `{"version":3,"activeWorkspaceId":"ws-1","workspaces":[{"id":"ws-1","name":"WS","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}]}`
	workspaceJSON := `{"id":"ws-1","name":"WS","collections":` + testCollectionsJSON + `,"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z"}`
	if err := collectionsstore.Save(indexJSON, []string{workspaceJSON}); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
}

func TestConvertDesktopCollection(t *testing.T) {
	collection, found, err := convertDesktopCollection(testCollectionsJSON, "coll-1")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if !found {
		t.Fatal("collection not found")
	}
	if collection.ID != "coll-1" || collection.Name != "API" || collection.Color != "#3b82f6" {
		t.Errorf("unexpected collection header: %+v", collection)
	}
	if len(collection.Children) != 2 {
		t.Fatalf("children = %d, want 2", len(collection.Children))
	}
	request := collection.Children[0]
	if request.Type != "request" || request.ID != "req-1" || len(request.Raw) == 0 {
		t.Errorf("unexpected request node: %+v", request)
	}
	folder := collection.Children[1]
	if folder.Type != "folder" || folder.ID != "fold-1" || len(folder.Children) != 1 {
		t.Errorf("unexpected folder node: %+v", folder)
	}
	if folder.Children[0].ID != "req-2" || folder.Children[0].Type != "request" {
		t.Errorf("unexpected nested node: %+v", folder.Children[0])
	}

	scoped, found, err := convertDesktopCollection(testCollectionsJSON, "coll-ws")
	if err != nil || !found {
		t.Fatalf("scoped convert: found=%v err=%v", found, err)
	}
	if scoped.Scope != "websocket" {
		t.Errorf("scope = %q, want websocket", scoped.Scope)
	}

	if _, found, err := convertDesktopCollection(testCollectionsJSON, "missing"); err != nil || found {
		t.Errorf("missing collection: found=%v err=%v, want false/nil", found, err)
	}
	if _, _, err := convertDesktopCollection(`not json`, "coll-1"); err == nil {
		t.Error("malformed JSON: want error")
	}
}

func TestAgentWorkspaceSourceLoadWorkspace(t *testing.T) {
	seedMainTestWorkspace(t)
	ref := agentmode.ThreadRef{ThreadID: "thread-1", Workspace: "api", WorkspaceID: "ws-1"}
	thread := agentmode.Thread{
		ID:          "thread-1",
		WorkspaceID: "ws-1",
		Workspace:   "api",
		Collection:  "coll-1",
		Environment: "env-1",
	}
	snapshot, err := (agentWorkspaceSource{}).LoadWorkspace(context.Background(), ref, thread)
	if err != nil {
		t.Fatalf("load workspace: %v", err)
	}
	if snapshot.Ref != ref {
		t.Errorf("snapshot ref = %+v, want %+v", snapshot.Ref, ref)
	}
	if snapshot.CollectionRef != "coll-1" {
		t.Errorf("collection ref = %q, want coll-1", snapshot.CollectionRef)
	}
	if snapshot.Collection.ID != "coll-1" || len(snapshot.Collection.Children) != 2 {
		t.Errorf("unexpected snapshot collection: %+v", snapshot.Collection)
	}
	if len(snapshot.Environments) != 1 || snapshot.Environments[0].ID != "env-1" {
		t.Fatalf("environments = %+v, want env-1", snapshot.Environments)
	}
	variables := snapshot.Environments[0].Variables
	if len(variables) != 3 {
		t.Fatalf("variables = %d, want 3", len(variables))
	}
	if !variables[1].Secret || variables[1].Key != "token" {
		t.Errorf("secret variable not mapped: %+v", variables[1])
	}

	// The converted raw payloads must resolve through the real resolver, the
	// same path the agent tools use.
	resolved, err := collectionresolve.ResolveRequests(snapshot.Collection)
	if err != nil {
		t.Fatalf("resolve requests: %v", err)
	}
	if len(resolved) != 2 {
		t.Fatalf("resolved = %d, want 2", len(resolved))
	}
	if resolved[0].Request.Method != "GET" || resolved[0].Request.URL != "https://api.example.com/health" {
		t.Errorf("first request = %+v", resolved[0].Request)
	}
	if resolved[1].Request.Method != "POST" || len(resolved[1].Request.Headers) != 1 {
		t.Errorf("second request = %+v", resolved[1].Request)
	}
}

func TestAgentWorkspaceSourceErrors(t *testing.T) {
	seedMainTestWorkspace(t)
	ref := agentmode.ThreadRef{ThreadID: "thread-1", Workspace: "api", WorkspaceID: "ws-1"}
	base := agentmode.Thread{ID: "thread-1", WorkspaceID: "ws-1", Workspace: "api", Collection: "coll-1"}

	if _, err := (agentWorkspaceSource{}).LoadWorkspace(context.Background(), ref, agentmode.Thread{}); err == nil {
		t.Error("empty thread: want error")
	}
	noCollection := base
	noCollection.Collection = ""
	if _, err := (agentWorkspaceSource{}).LoadWorkspace(context.Background(), ref, noCollection); err == nil {
		t.Error("empty collection: want error")
	}
	unknownWorkspace := base
	unknownWorkspace.WorkspaceID = "ws-missing"
	if _, err := (agentWorkspaceSource{}).LoadWorkspace(context.Background(), ref, unknownWorkspace); err == nil {
		t.Error("unknown workspace: want error")
	}
	unknownCollection := base
	unknownCollection.Collection = "coll-missing"
	if _, err := (agentWorkspaceSource{}).LoadWorkspace(context.Background(), ref, unknownCollection); err == nil {
		t.Error("unknown collection: want error")
	}
	if _, err := (agentWorkspaceSource{}).LoadWorkspace(nil, ref, base); err == nil { //nolint:staticcheck // the nil context is the case under test
		t.Error("nil context: want error")
	}
}

func TestAgentProjectAuthorizer(t *testing.T) {
	authorizer := agentProjectAuthorizer{}
	destination := agentmode.ProviderDestination{Endpoint: "https://api.openai.com/v1/chat/completions"}

	// API-workspace threads carry no project root: no project policy applies.
	if err := authorizer.AuthorizeProjectProvider(context.Background(), agentmode.Thread{}, destination); err != nil {
		t.Errorf("empty workspace: %v", err)
	}
	// A workspace that is not a directory is not a project either.
	if err := authorizer.AuthorizeProjectProvider(context.Background(), agentmode.Thread{Workspace: "api"}, destination); err != nil {
		t.Errorf("non-directory workspace: %v", err)
	}
	// A project directory without a policy file defaults to allowed.
	root := t.TempDir()
	if err := authorizer.AuthorizeProjectProvider(context.Background(), agentmode.Thread{Workspace: root}, destination); err != nil {
		t.Errorf("project without policy: %v", err)
	}
	// A project policy of "off" denies every provider, local included.
	if err := aipolicy.Save(root, aipolicy.Off); err != nil {
		t.Fatal(err)
	}
	if err := authorizer.AuthorizeProjectProvider(context.Background(), agentmode.Thread{Workspace: root}, destination); err == nil {
		t.Error("policy off: want denial for a cloud provider")
	}
	local := agentmode.ProviderDestination{Endpoint: "http://127.0.0.1:11434/v1/chat/completions"}
	if err := authorizer.AuthorizeProjectProvider(context.Background(), agentmode.Thread{Workspace: root}, local); err == nil {
		t.Error("policy off: want denial for a local provider too")
	}
	// A "local-only" policy denies cloud providers but allows loopback ones.
	if err := aipolicy.Save(root, aipolicy.LocalOnly); err != nil {
		t.Fatal(err)
	}
	if err := authorizer.AuthorizeProjectProvider(context.Background(), agentmode.Thread{Workspace: root}, destination); err == nil {
		t.Error("policy local-only: want denial for a cloud provider")
	}
	if err := authorizer.AuthorizeProjectProvider(context.Background(), agentmode.Thread{Workspace: root}, local); err != nil {
		t.Errorf("policy local-only with local provider: %v", err)
	}
	if err := authorizer.AuthorizeProjectProvider(nil, agentmode.Thread{}, destination); err == nil { //nolint:staticcheck // the nil context is the case under test
		t.Error("nil context: want error")
	}
}
