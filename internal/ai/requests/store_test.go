package requests

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
)

func TestSaveListFindDelete(t *testing.T) {
	openStorage(t)
	store := NewStore()

	if _, err := store.Save(SavedRequest{}); err == nil || !strings.Contains(err.Error(), "enter a name") {
		t.Fatalf("nameless save error = %v", err)
	}
	saved, err := store.Save(SavedRequest{
		Name:         "first",
		ConnectionID: "conn-1",
		Model:        "gpt-test-1",
		System:       "be helpful",
		Messages:     []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "hi"}}}},
		Variables:    []Variable{{Key: "name", Value: "World", Enabled: true}},
		TimeoutSec:   30,
	})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if len(saved) != 1 || saved[0].ID == "" {
		t.Fatalf("saved = %+v", saved)
	}
	id := saved[0].ID

	got, err := store.Find(id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "first" || got.ConnectionID != "conn-1" || got.TimeoutSec != 30 || len(got.Messages) != 1 || len(got.Variables) != 1 {
		t.Errorf("get = %+v", got)
	}

	// Update: empty scalars inherit, non-nil slices replace.
	updated, err := store.Save(SavedRequest{ID: id, Name: "renamed", Messages: []connections.Message{}})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated[0].Name != "renamed" || updated[0].ConnectionID != "conn-1" || updated[0].Model != "gpt-test-1" {
		t.Errorf("update lost inherited fields: %+v", updated[0])
	}
	if len(updated[0].Messages) != 0 {
		t.Errorf("update did not replace messages: %+v", updated[0].Messages)
	}
	if len(updated[0].Variables) != 1 {
		t.Errorf("update dropped variables it did not receive: %+v", updated[0].Variables)
	}
	if _, err := store.Save(SavedRequest{ID: "missing", Name: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update of a missing id error = %v", err)
	}

	list, err := store.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %d, %v", len(list), err)
	}
	remaining, err := store.Delete(id)
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	if len(remaining) != 0 {
		t.Errorf("remove left %d records", len(remaining))
	}
	if _, err := store.Find(id); !errors.Is(err, ErrNotFound) {
		t.Errorf("get after remove error = %v", err)
	}
	if _, err := store.Delete(id); !errors.Is(err, ErrNotFound) {
		t.Errorf("remove of a missing id error = %v", err)
	}
}

func TestSaveValidatesInput(t *testing.T) {
	openStorage(t)
	store := NewStore()
	cases := []struct {
		name  string
		input SavedRequest
		want  string
	}{
		{"variable without a name", SavedRequest{Name: "v", Variables: []Variable{{Value: "x", Enabled: true}}}, "variable has no name"},
		{"header without a name", SavedRequest{Name: "h", Headers: []connections.Header{{Value: "x", Enabled: true}}}, "header has no name"},
		{"authorization header", SavedRequest{Name: "a", Headers: []connections.Header{{Key: "Authorization", Value: "Bearer x", Enabled: true}}}, "managed by the AI connection"},
		{"api key header", SavedRequest{Name: "k", Headers: []connections.Header{{Key: "x-api-key", Value: "x", Enabled: true}}}, "managed by the AI connection"},
	}
	for _, tc := range cases {
		if _, err := store.Save(tc.input); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v, want %q", tc.name, err, tc.want)
		}
	}
	if list, err := store.List(); err != nil || len(list) != 0 {
		t.Fatalf("invalid input was saved: %+v, %v", list, err)
	}
}

func TestSaveStopsAtLimit(t *testing.T) {
	openStorage(t)
	store := NewStore()
	for i := range Limit {
		if _, err := store.Save(SavedRequest{Name: fmt.Sprintf("request-%d", i)}); err != nil {
			t.Fatalf("save %d: %v", i, err)
		}
	}
	if _, err := store.Save(SavedRequest{Name: "one too many"}); !errors.Is(err, ErrLimit) {
		t.Fatalf("limit error = %v", err)
	}
	list, err := store.List()
	if err != nil || len(list) != Limit {
		t.Fatalf("list = %d, %v", len(list), err)
	}
	// Editing at the limit still works.
	if _, err := store.Save(SavedRequest{ID: list[0].ID, Name: "edited"}); err != nil {
		t.Fatalf("editing at the limit: %v", err)
	}
}

func TestStoreSerializesConcurrentSaves(t *testing.T) {
	openStorage(t)
	store := NewStore()
	const savers = 8
	var wg sync.WaitGroup
	errs := make([]error, savers)
	for i := range savers {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, errs[index] = store.Save(SavedRequest{Name: fmt.Sprintf("concurrent-%d", index)})
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent save %d: %v", i, err)
		}
	}
	list, err := store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != savers {
		t.Fatalf("concurrent saves lost updates: %d records", len(list))
	}
}

func TestSavedRequestWireShape(t *testing.T) {
	openStorage(t)
	store := NewStore()
	saved, err := store.Save(SavedRequest{
		Name:         "wire",
		ConnectionID: "conn-1",
		Model:        "gpt-test-1",
		Messages:     []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "hi"}}}},
		Headers:      []connections.Header{{Key: "X-Custom", Value: "v", Enabled: true}},
		Variables:    []Variable{{Key: "name", Value: "World", Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := rawBucket(t, Bucket, recordsKey)
	text := string(raw)
	for _, field := range []string{`"id"`, `"name"`, `"connectionId"`, `"model"`, `"messages"`, `"settings"`, `"headers"`, `"variables"`} {
		if !strings.Contains(text, field) {
			t.Errorf("saved record misses the %s field: %s", field, text)
		}
	}
	// No key material field may ever appear in the record.
	for _, forbidden := range []string{"apiKey", "keyHint", "keyEncrypted", openAITestKey} {
		if strings.Contains(text, forbidden) {
			t.Errorf("saved record carries %q: %s", forbidden, text)
		}
	}
	encoded, err := jsonutil.Marshal(saved[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) == "" {
		t.Error("marshaled request is empty")
	}
}
