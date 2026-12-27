package oassync

import (
	"testing"
)

func diffSpec(paths map[string]any) map[string]any {
	return map[string]any{"openapi": "3.0.3", "info": map[string]any{"title": "Pets"}, "servers": []any{map[string]any{"url": "https://pets.example.test"}}, "paths": paths}
}

func getPetOperation(description string) map[string]any {
	return map[string]any{
		"operationId": "getPet",
		"description": description,
		"parameters":  []any{map[string]any{"name": "id", "in": "path", "required": true, "schema": map[string]any{"$ref": "#/components/schemas/Id"}}},
	}
}

// Port of the upstream TestCompareOpenAPIDocumentsFindsEachKindOfChange.
func TestCompareSpecDocumentsFindsEachKindOfChange(t *testing.T) {
	base := diffSpec(map[string]any{
		"/pets/{id}": map[string]any{"get": getPetOperation("one pet")},
		"/pets":      map[string]any{"post": map[string]any{"operationId": "createPet"}},
		"/legacy":    map[string]any{"delete": map[string]any{"operationId": "dropLegacy"}},
	})
	next := diffSpec(map[string]any{
		"/animals/{id}": map[string]any{"get": getPetOperation("one pet")},
		"/pets":         map[string]any{"post": map[string]any{"operationId": "createPet", "description": "now documented"}},
		"/owners":       map[string]any{"get": map[string]any{"operationId": "listOwners"}},
	})
	diff, err := CompareSpecDocuments(base, next)
	if err != nil {
		t.Fatalf("CompareSpecDocuments: %v", err)
	}
	if diff.InSync {
		t.Fatal("diff says in sync")
	}
	want := map[string][]Change{
		"added":   {{Operation: "GET /owners"}},
		"changed": {{Operation: "POST /pets"}},
		"moved":   {{Operation: "GET /animals/{id}", From: "GET /pets/{id}"}},
		"removed": {{Operation: "DELETE /legacy"}},
	}
	got := map[string][]Change{"added": diff.Added, "changed": diff.Changed, "moved": diff.Moved, "removed": diff.Removed}
	for kind, changes := range want {
		if len(got[kind]) != len(changes) || (len(changes) > 0 && got[kind][0] != changes[0]) {
			t.Fatalf("%s = %+v, want %+v", kind, got[kind], changes)
		}
	}
}

// Port of the upstream TestCompareOpenAPIDocumentsFollowsReferencesAndIgnoresExtensions.
func TestCompareSpecDocumentsFollowsReferencesAndIgnoresExtensions(t *testing.T) {
	withSchema := func(kind string) map[string]any {
		spec := diffSpec(map[string]any{"/pets/{id}": map[string]any{"get": getPetOperation("one pet")}})
		spec["components"] = map[string]any{"schemas": map[string]any{"Id": map[string]any{"type": kind}}}
		spec["x-generated-at"] = kind
		return spec
	}
	if diff, err := CompareSpecDocuments(withSchema("string"), withSchema("string")); err != nil || !diff.InSync {
		t.Fatalf("identical specs drifted: %+v, %v", diff, err)
	}
	diff, err := CompareSpecDocuments(withSchema("string"), withSchema("integer"))
	if err != nil {
		t.Fatalf("CompareSpecDocuments: %v", err)
	}
	if diff.InSync || len(diff.Changed) != 1 || diff.Changed[0].Operation != "GET /pets/{id}" {
		t.Fatalf("a changed referenced schema was not reported: %+v", diff)
	}
	moved := withSchema("string")
	moved["servers"] = []any{map[string]any{"url": "https://v2.example.test"}}
	diff, err = CompareSpecDocuments(withSchema("string"), moved)
	if err != nil {
		t.Fatalf("CompareSpecDocuments: %v", err)
	}
	if diff.InSync || diff.Changed[0].Operation != "servers" {
		t.Fatalf("a server change was not reported: %+v", diff)
	}
}

// Port of the upstream TestCompareOpenAPIDocumentsSurvivesRecursiveSchemas.
func TestCompareSpecDocumentsSurvivesRecursiveSchemas(t *testing.T) {
	spec := diffSpec(map[string]any{"/nodes": map[string]any{"get": map[string]any{"responses": map[string]any{"200": map[string]any{"content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Node"}}}}}}}})
	spec["components"] = map[string]any{"schemas": map[string]any{"Node": map[string]any{"type": "object", "properties": map[string]any{"children": map[string]any{"type": "array", "items": map[string]any{"$ref": "#/components/schemas/Node"}}}}}}
	diff, err := CompareSpecDocuments(spec, spec)
	if err != nil {
		t.Fatalf("CompareSpecDocuments: %v", err)
	}
	if !diff.InSync {
		t.Fatalf("recursive spec drifted from itself: %+v", diff)
	}
}

func TestCompareSpecDocumentsIdenticalSpecsAreInSync(t *testing.T) {
	spec := diffSpec(map[string]any{"/pets": map[string]any{"get": map[string]any{"operationId": "listPets"}}})
	diff, err := CompareSpecDocuments(spec, spec)
	if err != nil {
		t.Fatalf("CompareSpecDocuments: %v", err)
	}
	if !diff.InSync || len(diff.Added)+len(diff.Removed)+len(diff.Changed)+len(diff.Moved) != 0 {
		t.Fatalf("identical specs diffed: %+v", diff)
	}
}
