package requests

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func TestCovRequestStoreRejectsBlankIDsBeforeStorage(t *testing.T) {
	store := NewStore()
	if _, err := store.Find(" \t"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Find blank id error = %v, want ErrNotFound", err)
	}
	if _, err := store.Delete(" \n"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete blank id error = %v, want ErrNotFound", err)
	}
}

func TestCovRequestStoreRejectsCorruptPayloadsWithoutEchoingThem(t *testing.T) {
	for _, test := range []struct {
		name    string
		payload string
	}{
		{name: "malformed record array", payload: "not-json"},
		{name: "invalid record in array", payload: "[1]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			openStorage(t)
			if err := storage.Put(Bucket, recordsKey, []byte(test.payload)); err != nil {
				t.Fatal(err)
			}
			_, err := NewStore().List()
			if err == nil || err.Error() != "saved AI requests are corrupt" {
				t.Fatalf("error = %v, want corrupt-store error", err)
			}
			if strings.Contains(err.Error(), test.payload) {
				t.Fatalf("error echoes corrupt payload: %q", err)
			}
		})
	}
}

func TestCovRequestStoreRejectsUnsupportedLegacyRecordBeforeWriting(t *testing.T) {
	openStorage(t)
	payload := `[{"id":"legacy","name":"legacy","settings":{"stream":true}}]`
	if err := storage.Put(Bucket, recordsKey, []byte(payload)); err != nil {
		t.Fatal(err)
	}
	_, err := NewStore().Save(SavedRequest{Name: "new-request"})
	if err == nil || !strings.Contains(err.Error(), "a saved AI request uses unsupported features") {
		t.Fatalf("error = %v, want legacy-feature rejection", err)
	}
	raw, getErr := storage.Get(Bucket, recordsKey)
	if getErr != nil {
		t.Fatal(getErr)
	}
	if string(raw) != payload {
		t.Fatalf("failed save changed the legacy payload: %s", raw)
	}
}

func TestCovRequestStoreReportsClosedStorage(t *testing.T) {
	openStorage(t)
	storage.Close()
	store := NewStore()
	for _, test := range []struct {
		name string
		call func() error
	}{
		{name: "list", call: func() error { _, err := store.List(); return err }},
		{name: "find", call: func() error { _, err := store.Find("id"); return err }},
		{name: "save", call: func() error { _, err := store.Save(SavedRequest{Name: "x"}); return err }},
		{name: "delete", call: func() error { _, err := store.Delete("id"); return err }},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := test.call(); err == nil || !strings.Contains(err.Error(), "reading saved AI requests") {
				t.Fatalf("error = %v, want storage read failure", err)
			}
		})
	}
	if err := store.save(nil); err == nil {
		t.Fatal("save to closed storage must fail")
	}
}

func TestCovRequestStoreSaveNilWritesEmptyArray(t *testing.T) {
	openStorage(t)
	if err := NewStore().save(nil); err != nil {
		t.Fatalf("save nil: %v", err)
	}
	if raw := rawBucket(t, Bucket, recordsKey); string(raw) != "[]" {
		t.Fatalf("saved nil records = %s, want []", raw)
	}
}

func TestCovRequestStoreDoesNotWriteUnmarshalableSettings(t *testing.T) {
	openStorage(t)
	nan := math.NaN()
	_, err := NewStore().Save(SavedRequest{
		Name: "invalid-settings", Settings: connections.Settings{Temperature: &nan},
	})
	if err == nil || !strings.Contains(err.Error(), "saving AI requests") {
		t.Fatalf("error = %v, want save serialization failure", err)
	}
	if raw := rawBucket(t, Bucket, recordsKey); len(raw) != 0 {
		t.Fatalf("invalid settings were persisted: %s", raw)
	}
}

func TestCovRequestBuildRecordUpdateInheritance(t *testing.T) {
	existing := SavedRequest{
		ID: "request-id", Name: "saved", ConnectionID: "connection-id",
		Provider: connections.ProviderOpenAI, Model: "saved-model", System: "saved-system",
		TimeoutSec: 30, Settings: connections.Settings{MaxTokens: 100},
		Messages:  []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "saved"}}}},
		Headers:   []connections.Header{{Key: "X-Saved", Value: "saved", Enabled: true}},
		Variables: []Variable{{Key: "saved", Value: "saved", Enabled: true}},
	}
	updated, err := buildRecord([]SavedRequest{existing}, SavedRequest{
		ID: " request-id ", Name: " updated ", Settings: connections.Settings{MaxTokens: 200},
		Headers: []connections.Header{}, Variables: []Variable{{Key: "new", Value: "new", Enabled: true}},
	})
	if err != nil {
		t.Fatalf("buildRecord update: %v", err)
	}
	if updated.ID != "request-id" || updated.Name != "updated" || updated.TimeoutSec != 30 {
		t.Errorf("updated identity/inherited timeout = %+v", updated)
	}
	if updated.Settings.MaxTokens != 200 || len(updated.Headers) != 0 || len(updated.Variables) != 1 || updated.Variables[0].Key != "new" {
		t.Errorf("updated settings/slices = %+v", updated)
	}
	if len(updated.Messages) != 1 || updated.Messages[0].Blocks[0].Text != "saved" {
		t.Errorf("nil messages did not inherit: %+v", updated.Messages)
	}

	inherited, err := buildRecord([]SavedRequest{updated}, SavedRequest{ID: "request-id", Name: "updated"})
	if err != nil {
		t.Fatalf("buildRecord inheritance: %v", err)
	}
	if inherited.Settings.MaxTokens != 200 || inherited.TimeoutSec != 30 || len(inherited.Variables) != 1 || len(inherited.Messages) != 1 {
		t.Fatalf("zero update did not inherit saved fields: %+v", inherited)
	}
}

func TestCovRequestValidateRecordHeaderAndFeatureRules(t *testing.T) {
	valid := SavedRequest{
		Variables: []Variable{{Enabled: false}},
		Headers: []connections.Header{
			{Enabled: false},
			{Key: "Authorization", Enabled: false},
		},
	}
	if err := validateRecord(valid); err != nil {
		t.Fatalf("disabled empty/auth headers must be ignored: %v", err)
	}
	for _, key := range []string{"http-referer", "x-title"} {
		t.Run(key, func(t *testing.T) {
			err := validateRecord(SavedRequest{Headers: []connections.Header{{Key: key, Enabled: true}}})
			if err == nil || !strings.Contains(err.Error(), "managed by the AI connection") {
				t.Fatalf("error = %v, want connection-owned header rejection", err)
			}
		})
	}
	if err := validateRecord(SavedRequest{Settings: connections.Settings{Stream: true}}); err == nil || !strings.Contains(err.Error(), unsupportedStreaming) {
		t.Fatalf("stream validation error = %v", err)
	}
}

func TestCovRequestCloneRequestDeepCopiesSettingsAndSlices(t *testing.T) {
	temperature := 0.25
	topP := 0.75
	original := SavedRequest{
		Settings:  connections.Settings{Temperature: &temperature, TopP: &topP},
		Messages:  []connections.Message{{Role: "user", Blocks: []connections.Block{{Type: connections.BlockText, Text: "original"}}}},
		Headers:   []connections.Header{{Key: "X-Test", Value: "original", Enabled: true}},
		Variables: []Variable{{Key: "key", Value: "original", Enabled: true}},
	}
	cloned := cloneRequest(original)
	*cloned.Settings.Temperature = 99
	*cloned.Settings.TopP = 99
	cloned.Messages[0].Blocks[0].Text = "changed"
	cloned.Headers[0].Value = "changed"
	cloned.Variables[0].Value = "changed"
	if *original.Settings.Temperature != temperature || *original.Settings.TopP != topP {
		t.Fatal("cloneSettings aliased scalar pointers")
	}
	if original.Messages[0].Blocks[0].Text != "original" || original.Headers[0].Value != "original" || original.Variables[0].Value != "original" {
		t.Fatal("cloneRequest aliased nested slices")
	}
}
