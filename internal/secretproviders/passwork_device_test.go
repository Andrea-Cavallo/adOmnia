package secretproviders

import (
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

func savePassworkTestProvider(t *testing.T, store *Store, address string) secrets.Config {
	t.Helper()
	config, err := store.SaveProvider("default", map[string]any{
		"id": "passwork", "type": "passwork", "address": address,
		"auth": map[string]any{"method": "token"},
	}, nil)
	if err != nil {
		t.Fatalf("save Passwork provider: %v", err)
	}
	return config
}

func TestPassworkDeviceCachesAndRotatesCredentials(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	config := savePassworkTestProvider(t, store, "https://passwork.example.test")
	if err := store.SetCredential("default", config.ID, "passworkToken", "access-old"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetCredential("default", config.ID, "passworkRefreshToken", "refresh-old"); err != nil {
		t.Fatal(err)
	}

	device := store.PassworkDevice("default", config)
	if device == nil || device != store.PassworkDevice("default", config) {
		t.Fatal("same provider binding must reuse its device")
	}
	previous := device.Read()
	if previous.AccessToken != "access-old" || previous.RefreshToken != "refresh-old" {
		t.Fatalf("initial credentials = %+v", previous)
	}
	next := secrets.PassworkCredentials{AccessToken: "access-new", RefreshToken: "refresh-new"}
	if err := device.Save(previous, next); err != nil {
		t.Fatalf("rotate credentials: %v", err)
	}
	if got := device.Read(); got != next {
		t.Fatalf("rotated credentials = %+v, want %+v", got, next)
	}
}

func TestPassworkDeviceRejectsStaleRotation(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	config := savePassworkTestProvider(t, store, "https://passwork.example.test")
	for name, value := range map[string]string{"passworkToken": "access-old", "passworkRefreshToken": "refresh-old"} {
		if err := store.SetCredential("default", config.ID, name, value); err != nil {
			t.Fatal(err)
		}
	}
	stale := store.PassworkDevice("default", config)
	previous := stale.Read()
	if err := store.SetCredential("default", config.ID, "passworkToken", "access-replacement"); err != nil {
		t.Fatal(err)
	}
	err := stale.Save(previous, secrets.PassworkCredentials{AccessToken: "access-late", RefreshToken: "refresh-late"})
	if err == nil {
		t.Fatal("stale rotation overwrote newer credentials")
	}
	current := store.PassworkDevice("default", config).Read()
	if current.AccessToken != "access-replacement" || current.RefreshToken != "refresh-old" {
		t.Fatalf("credentials after stale rotation = %+v", current)
	}
}

func TestPassworkDeviceInvalidatesOnConfigAndTrustChanges(t *testing.T) {
	fakeKeyring(t)
	store := openStore(t)
	config := savePassworkTestProvider(t, store, "https://passwork.example.test")
	if err := store.SetCredential("default", config.ID, "passworkToken", "access"); err != nil {
		t.Fatal(err)
	}
	device := store.PassworkDevice("default", config)
	if err := store.SetTrusted("default", config.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := device.Read(); got != (secrets.PassworkCredentials{}) {
		t.Fatalf("untrusted device returned credentials: %+v", got)
	}
	if err := store.SetTrusted("default", config.ID, true); err != nil {
		t.Fatal(err)
	}
	changed := savePassworkTestProvider(t, store, "https://other.example.test")
	if got := device.Read(); got != (secrets.PassworkCredentials{}) {
		t.Fatalf("device survived a config change: %+v", got)
	}
	if store.PassworkDevice("default", changed) == device {
		t.Fatal("changed config reused the old device")
	}
}
