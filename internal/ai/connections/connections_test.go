package connections

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	"github.com/zalando/go-keyring"
)

// fakeKeyring replaces the OS keyring with an in-memory map for the test.
func fakeKeyring(t *testing.T) map[string]string {
	t.Helper()
	store := map[string]string{}
	var mutex sync.Mutex
	prevGet, prevSet, prevDelete := keyGet, keySet, keyDelete
	keyGet = func(service, user string) (string, error) {
		mutex.Lock()
		defer mutex.Unlock()
		value, ok := store[service+"/"+user]
		if !ok {
			return "", keyring.ErrNotFound
		}
		return value, nil
	}
	keySet = func(service, user, value string) error {
		mutex.Lock()
		defer mutex.Unlock()
		store[service+"/"+user] = value
		return nil
	}
	keyDelete = func(service, user string) error {
		mutex.Lock()
		defer mutex.Unlock()
		if _, ok := store[service+"/"+user]; !ok {
			return keyring.ErrNotFound
		}
		delete(store, service+"/"+user)
		return nil
	}
	t.Cleanup(func() { keyGet, keySet, keyDelete = prevGet, prevSet, prevDelete })
	return store
}

func openStore(t *testing.T) *Store {
	t.Helper()
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
	return NewStore()
}

func TestSaveConnectionStoresKeyInKeyringAndExposesOnlyHasKey(t *testing.T) {
	keys := fakeKeyring(t)
	store := openStore(t)
	const key = "sk-ant-api03-supersecretvalue-XYZ"

	list, err := store.Save(ConnectionInput{Kind: KindAnthropic, Key: key, Model: "claude-sonnet-4-5"})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("connections = %d, want 1", len(list))
	}
	got := list[0]
	if got.Label != "Anthropic" || got.BaseURL != anthropicAPIBase || got.Provider != ProviderAnthropic {
		t.Fatalf("unexpected connection: %+v", got)
	}
	if !got.HasKey || !got.Default {
		t.Fatalf("hasKey/default wrong: %+v", got)
	}
	if stored := keys[keyringService+"/"+got.ID]; stored != key {
		t.Fatalf("keyring entry = %q, want the saved key", stored)
	}
	raw, err := storage.Get(Bucket, recordsKey)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "supersecret") || strings.Contains(string(raw), key) || strings.Contains(string(raw), "keyHint") {
		t.Fatalf("stored record leaks key material: %s", raw)
	}
}

func TestSaveConnectionValidatesInput(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	cases := []struct {
		name  string
		input ConnectionInput
		want  string
	}{
		{"cloud needs a key", ConnectionInput{Kind: KindOpenAI}, "enter the API key"},
		{"compatible needs a URL", ConnectionInput{Kind: KindCompatible}, "enter the base URL"},
		{"URL must be http", ConnectionInput{Kind: KindCompatible, BaseURL: "ftp://x"}, "not an http or https URL"},
		{"unknown kind", ConnectionInput{Kind: "gemini", Key: "k"}, "unknown AI connection type"},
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

func TestSaveConnectionNormalizesBaseURL(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	list, err := store.Save(ConnectionInput{Kind: KindCompatible, BaseURL: "https://llm.example.com/v1/chat/completions/"})
	if err != nil {
		t.Fatal(err)
	}
	if list[0].BaseURL != "https://llm.example.com/v1" {
		t.Fatalf("base URL = %q", list[0].BaseURL)
	}
}

func TestNormalizeBaseURL(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"https://x.test/v1", "https://x.test/v1", false},
		{"  https://x.test/v1/  ", "https://x.test/v1", false},
		{"https://x.test/v1/models", "https://x.test/v1", false},
		{"https://x.test/v1/messages/", "https://x.test/v1", false},
		{"http://127.0.0.1:11434/v1", "http://127.0.0.1:11434/v1", false},
		{"", "", true},
		{"   ", "", true},
		{"ftp://x.test", "", true},
		{"https://", "", true},
		{"not-a-url", "", true},
	}
	for _, tc := range cases {
		got, err := NormalizeBaseURL(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("NormalizeBaseURL(%q) = %q, want error", tc.in, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("NormalizeBaseURL(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestEditConnectionKeepsKeyAndRefusesKindChange(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	first, err := store.Save(ConnectionInput{Kind: KindOpenAI, Key: "sk-proj-abcdefghijklmnop"})
	if err != nil {
		t.Fatal(err)
	}
	id := first[0].ID

	edited, err := store.Save(ConnectionInput{ID: id, Label: "Work", Model: "gpt-5"})
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	got := edited[0]
	if got.Label != "Work" || got.Model != "gpt-5" || !got.HasKey {
		t.Fatalf("edit lost data: %+v", got)
	}
	if got.BaseURL != first[0].BaseURL || got.Kind != first[0].Kind {
		t.Fatalf("edit changed inherited fields: %+v", got)
	}
	if _, err := store.Save(ConnectionInput{ID: id, Kind: KindAnthropic}); err == nil || !strings.Contains(err.Error(), "cannot change") {
		t.Fatalf("kind change error = %v", err)
	}
	if _, err := store.Save(ConnectionInput{ID: "missing", Kind: KindOpenAI}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing id error = %v", err)
	}
}

func TestUpdateWithEmptyKeyKeepsTheSavedKey(t *testing.T) {
	keys := fakeKeyring(t)
	store := openStore(t)
	first, err := store.Save(ConnectionInput{Kind: KindOpenAI, Key: "sk-proj-abcdefghijklmnop"})
	if err != nil {
		t.Fatal(err)
	}
	id := first[0].ID
	if _, err := store.Save(ConnectionInput{ID: id, Model: "gpt-5"}); err != nil {
		t.Fatal(err)
	}
	if stored := keys[keyringService+"/"+id]; stored != "sk-proj-abcdefghijklmnop" {
		t.Fatalf("key replaced by an empty update: %q", stored)
	}
	// A cloud connection whose key vanished from the keyring must ask for it again.
	delete(keys, keyringService+"/"+id)
	if _, err := store.Save(ConnectionInput{ID: id, Model: "gpt-6"}); err == nil || !strings.Contains(err.Error(), "enter the API key") {
		t.Fatalf("keyless cloud update error = %v", err)
	}
}

func TestDeleteDefaultPromotesNextConnection(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	if _, err := store.Save(ConnectionInput{Kind: KindOpenAI, Key: "sk-one-1234567890"}); err != nil {
		t.Fatal(err)
	}
	list, err := store.Save(ConnectionInput{Kind: KindLocal, BaseURL: "http://127.0.0.1:1234/v1"})
	if err != nil {
		t.Fatal(err)
	}
	first, second := list[0], list[1]
	if !first.Default || second.Default {
		t.Fatalf("first connection should be the default: %+v", list)
	}

	list, err = store.MakeDefault(second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if list[0].Default || !list[1].Default {
		t.Fatalf("default did not move: %+v", list)
	}
	list, err = store.Delete(second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != first.ID || !list[0].Default {
		t.Fatalf("after removal: %+v", list)
	}
	if _, err := store.MakeDefault("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing default error = %v", err)
	}
	if _, err := store.Delete("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing remove error = %v", err)
	}
}

func TestDeleteDeletesTheKeyringEntry(t *testing.T) {
	keys := fakeKeyring(t)
	store := openStore(t)
	list, err := store.Save(ConnectionInput{Kind: KindOpenAI, Key: "sk-one-1234567890"})
	if err != nil {
		t.Fatal(err)
	}
	id := list[0].ID
	if _, err := store.Delete(id); err != nil {
		t.Fatal(err)
	}
	if _, ok := keys[keyringService+"/"+id]; ok {
		t.Fatal("keyring entry survived the removal")
	}
}

func TestSaveConnectionStopsAtLimit(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	for i := range Limit {
		if _, err := store.Save(ConnectionInput{Kind: KindLocal, BaseURL: fmt.Sprintf("http://127.0.0.1:%d/v1", 8000+i)}); err != nil {
			t.Fatalf("connection %d: %v", i, err)
		}
	}
	if _, err := store.Save(ConnectionInput{Kind: KindLocal, BaseURL: "http://127.0.0.1:9999/v1"}); !errors.Is(err, ErrLimit) {
		t.Fatalf("limit error = %v", err)
	}
	list, err := store.List()
	if err != nil || len(list) != Limit {
		t.Fatalf("list = %d connections, %v", len(list), err)
	}
	// Editing at the limit still works.
	if _, err := store.Save(ConnectionInput{ID: list[0].ID, Model: "llama"}); err != nil {
		t.Fatalf("editing at the limit: %v", err)
	}
}

func TestListDerivesHasKeyFromTheKeyring(t *testing.T) {
	keys := fakeKeyring(t)
	store := openStore(t)
	list, err := store.Save(ConnectionInput{Kind: KindOpenAI, Key: "sk-one-1234567890"})
	if err != nil {
		t.Fatal(err)
	}
	id := list[0].ID
	// The key disappears outside adOmnia (user clears the OS credential):
	// the view must stop claiming it.
	delete(keys, keyringService+"/"+id)
	got, err := store.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.HasKey {
		t.Fatalf("HasKey = true although the keyring entry is gone: %+v", got)
	}
}

func TestDefaultConnection(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	if _, err := store.Default(); err == nil {
		t.Fatal("empty store must not have a default")
	}
	if _, err := store.Save(ConnectionInput{Kind: KindLocal, BaseURL: "http://127.0.0.1:1234/v1"}); err != nil {
		t.Fatal(err)
	}
	second, err := store.Save(ConnectionInput{Kind: KindLocal, BaseURL: "http://127.0.0.1:5678/v1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.MakeDefault(second[1].ID); err != nil {
		t.Fatal(err)
	}
	def, err := store.Default()
	if err != nil {
		t.Fatal(err)
	}
	if def.ID != second[1].ID {
		t.Fatalf("default = %q, want %q", def.ID, second[1].ID)
	}
}

func TestStoreSerializesConcurrentSaves(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	var wg sync.WaitGroup
	errs := make([]error, Limit)
	for i := range Limit {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, errs[index] = store.Save(ConnectionInput{Kind: KindLocal, BaseURL: fmt.Sprintf("http://127.0.0.1:%d/v1", 9000+index)})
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
	if len(list) != Limit {
		t.Fatalf("concurrent saves lost updates: %d connections", len(list))
	}
	defaults := 0
	for _, c := range list {
		if c.Default {
			defaults++
		}
	}
	if defaults != 1 {
		t.Fatalf("default invariant broken: %d defaults", defaults)
	}
}
