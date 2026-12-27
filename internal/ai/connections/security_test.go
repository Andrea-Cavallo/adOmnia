package connections

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
)

func TestCredentialAccessorAndMetadataNeverExposeKey(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	const key = "sk-connection-canary-123456"
	var decoded ConnectionInput
	if err := json.Unmarshal([]byte(`{"kind":"openai","key":"`+key+`"}`), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Key != key {
		t.Fatal("write-only key input was not decoded")
	}
	saved, err := store.Save(ConnectionInput{Kind: KindOpenAI, Key: key, Model: "gpt-test"})
	if err != nil {
		t.Fatal(err)
	}
	id := saved[0].ID
	credential, err := store.Credential(id)
	if err != nil || credential != key {
		t.Fatalf("Credential() = %q, %v", credential, err)
	}
	if _, err := store.Credential("missing"); !errors.Is(err, ErrCredentialNotFound) {
		t.Fatalf("missing credential error = %v", err)
	}

	view, err := store.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	encodedView, err := jsonutil.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	encodedSaved, err := jsonutil.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	encodedMetadata, err := jsonutil.Marshal(SupportedMetadata())
	if err != nil {
		t.Fatal(err)
	}
	encodedInput, err := jsonutil.Marshal(ConnectionInput{Kind: KindOpenAI, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := storage.Get(Bucket, recordsKey)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"view": string(encodedView), "saved": string(encodedSaved), "metadata": string(encodedMetadata), "input": string(encodedInput), "record": string(raw)} {
		if strings.Contains(value, key) || strings.Contains(value, "keyHint") || strings.Contains(value, "keyEncrypted") {
			t.Errorf("%s exposes credential material: %s", name, value)
		}
	}
}

func TestConnectionKeyringErrorsAreRedacted(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	const key = "sk-keyring-error-canary-123456"
	originalSet := keySet
	keySet = func(_, _, value string) error {
		return fmt.Errorf("keyring rejected %s", value)
	}
	t.Cleanup(func() { keySet = originalSet })

	_, err := store.Save(ConnectionInput{Kind: KindOpenAI, Key: key})
	if err == nil {
		t.Fatal("keyring failure must fail the save")
	}
	if strings.Contains(err.Error(), key) {
		t.Fatalf("error leaks credential: %q", err)
	}
	if !strings.Contains(err.Error(), "[your key]") {
		t.Fatalf("error has no redaction marker: %q", err)
	}
	if records, listErr := store.List(); listErr != nil || len(records) != 0 {
		t.Fatalf("failed save persisted records: %+v, %v", records, listErr)
	}
}

func TestConnectionValidationErrorsAreRedacted(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	const key = "sk-validation-canary-123456"
	_, err := store.Save(ConnectionInput{Kind: key, Key: key})
	if err == nil || strings.Contains(err.Error(), key) {
		t.Fatalf("validation error leaks credential: %v", err)
	}
	_, err = store.Save(ConnectionInput{Kind: KindOpenAI, Key: key, Label: key})
	if err == nil || !strings.Contains(err.Error(), "must not be repeated") {
		t.Fatalf("metadata credential error = %v", err)
	}
	if records, listErr := store.List(); listErr != nil || len(records) != 0 {
		t.Fatalf("credential metadata was persisted: %+v, %v", records, listErr)
	}
}

func TestRedactKeysHandlesShortAndEncodedValues(t *testing.T) {
	const short = "xy"
	if got := RedactKey("provider echoed xy", short); strings.Contains(got, short) {
		t.Fatalf("short credential survived: %q", got)
	}
	secret := "sk-\"\\\n-canary"
	encoded, err := jsonutil.Marshal(secret)
	if err != nil {
		t.Fatal(err)
	}
	escaped := string(encoded[1 : len(encoded)-1])
	queryEscaped := url.QueryEscape(secret)
	message := "literal " + secret + " escaped " + escaped + " url " + queryEscaped
	redacted := RedactKey(message, secret)
	if strings.Contains(redacted, secret) || strings.Contains(redacted, escaped) || strings.Contains(redacted, queryEscaped) {
		t.Fatalf("encoded credential survived: %q", redacted)
	}
}
