package secretproviders

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func covStoreWriteRawRecord(t *testing.T, workspaceID, providerID string, raw []byte) {
	t.Helper()
	if err := storage.Put(Bucket, recordKey(workspaceID, providerID), raw); err != nil {
		t.Fatalf("write raw provider record: %v", err)
	}
}

func covStoreWriteRecord(t *testing.T, workspaceID, providerID string, rec record) {
	t.Helper()
	raw, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("marshal provider record: %v", err)
	}
	covStoreWriteRawRecord(t, workspaceID, providerID, raw)
}

func covStoreBoolPointer(value bool) *bool {
	return &value
}

func TestCovStoreProvidersAndListRecordsHandleCorruptRecords(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	if _, err := store.SaveProvider("team-a", map[string]any{"id": "valid", "type": "env"}, nil); err != nil {
		t.Fatal(err)
	}
	covStoreWriteRawRecord(t, "team-a", "broken", []byte("{not-json"))
	covStoreWriteRecord(t, "team-a", "invalid", record{
		Config:  map[string]any{"id": "Bad ID", "type": "env"},
		Trusted: true,
	})
	covStoreWriteRecord(t, "team-b", "other", record{
		Config: map[string]any{"id": "other", "type": "env"},
	})

	configs, err := store.Providers(" team-a ")
	if err != nil {
		t.Fatal(err)
	}
	if len(configs) != 1 || configs[0].ID != "valid" {
		t.Fatalf("Providers returned %+v, want only the valid team-a provider", configs)
	}

	records, err := store.ListRecords(" team-a ")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("ListRecords returned %d records, want 3: %+v", len(records), records)
	}
	byID := make(map[string]RecordInfo, len(records))
	for _, info := range records {
		byID[info.ID] = info
	}
	broken := byID["broken"]
	if !strings.HasPrefix(broken.Problem, "corrupt record:") || broken.Config != nil {
		t.Errorf("corrupt record info = %+v, want a corrupt-record problem and no config", broken)
	}
	invalid := byID["invalid"]
	if invalid.Problem == "" || strings.HasPrefix(invalid.Problem, "corrupt record:") {
		t.Errorf("invalid config problem = %q, want a validation problem", invalid.Problem)
	}
	if invalid.Config == nil || !invalid.Trusted {
		t.Errorf("invalid config info = %+v, want its persisted config and trust flag", invalid)
	}
	valid := byID["valid"]
	if valid.Problem != "" || valid.Config == nil || !valid.Trusted {
		t.Errorf("valid record info = %+v, want a trusted config without a problem", valid)
	}
	if store.Trusted("team-a", secrets.Config{ID: "broken"}) {
		t.Error("a corrupt record must not be trusted")
	}
}

func TestCovStoreSaveProviderTrustDefaultsAndPreservation(t *testing.T) {
	keyring := fakeKeyring(t)
	store := openStore(t)
	envRaw := map[string]any{"id": "env", "type": "env", "name": "before"}
	commandRaw := map[string]any{"id": "command", "type": "command", "command": []any{"pass", "show"}}
	if _, err := store.SaveProvider("default", envRaw, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveProvider("default", commandRaw, nil); err != nil {
		t.Fatal(err)
	}
	if !store.Trusted("default", secrets.Config{ID: "env"}) {
		t.Error("a new environment provider must default to trusted")
	}
	if store.Trusted("default", secrets.Config{ID: "command"}) {
		t.Error("a new command provider must default to untrusted")
	}

	if _, err := store.SaveProvider("default", map[string]any{"id": "private", "type": "env"}, covStoreBoolPointer(false)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveProvider("default", map[string]any{"id": "trusted-command", "type": "command", "command": []any{"pass"}}, covStoreBoolPointer(true)); err != nil {
		t.Fatal(err)
	}
	if store.Trusted("default", secrets.Config{ID: "private"}) {
		t.Error("an explicit false trust value was not preserved")
	}
	if !store.Trusted("default", secrets.Config{ID: "trusted-command"}) {
		t.Error("an explicit true trust value was not preserved")
	}

	if err := store.SetCredential("default", "env", "token", "secret"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetTrusted("default", "env", false); err != nil {
		t.Fatal(err)
	}
	envRaw["name"] = "after"
	if _, err := store.SaveProvider("default", envRaw, nil); err != nil {
		t.Fatal(err)
	}
	rec, err := store.loadRecord("default", "env")
	if err != nil {
		t.Fatal(err)
	}
	if rec.Trusted {
		t.Error("saving with nil trust must preserve the existing false value")
	}
	if !slices.Equal(rec.CredentialNames, []string{"token"}) {
		t.Errorf("credential names after provider save = %v, want [token]", rec.CredentialNames)
	}
	if got := keyring[keyringService+"/"+credentialUser("default", "env", "token")]; got != "secret" {
		t.Errorf("provider save changed the keyring value to %q", got)
	}

	if _, err := store.SaveProvider("default", envRaw, covStoreBoolPointer(true)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveProvider("default", envRaw, nil); err != nil {
		t.Fatal(err)
	}
	rec, err = store.loadRecord("default", "env")
	if err != nil {
		t.Fatal(err)
	}
	if !rec.Trusted || !slices.Equal(rec.CredentialNames, []string{"token"}) {
		t.Errorf("explicit trust or credential names were not preserved: %+v", rec)
	}

	if err := store.SetTrusted("default", "command", true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveProvider("default", commandRaw, nil); err != nil {
		t.Fatal(err)
	}
	if !store.Trusted("default", secrets.Config{ID: "command"}) {
		t.Error("saving a command provider with nil trust must preserve explicit trust")
	}
}

func TestCovStoreSaveProviderRejectsUnserializableConfig(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	_, err := store.SaveProvider("default", map[string]any{
		"id": "env", "type": "env", "unsupported": make(chan int),
	}, nil)
	if err == nil {
		t.Fatal("SaveProvider accepted a config that JSON cannot persist")
	}
	records, listErr := store.ListRecords("default")
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(records) != 0 {
		t.Fatalf("failed SaveProvider persisted records: %+v", records)
	}
}

func TestCovStoreWorkspacesSkipsMalformedKeysAndDuplicates(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	for _, key := range []string{"orphan", "team-b/one", "team-a/one", "team-a/two", "team-b/two"} {
		if err := storage.Put(Bucket, key, []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
	}
	workspaces, err := store.Workspaces()
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(workspaces)
	if !slices.Equal(workspaces, []string{"team-a", "team-b"}) {
		t.Fatalf("Workspaces = %v, want [team-a team-b]", workspaces)
	}
}
