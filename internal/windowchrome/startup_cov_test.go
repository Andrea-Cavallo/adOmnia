package windowchrome

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

func TestNormalizeAndHelpersCov(t *testing.T) {
	cases := map[string]string{
		"":             App,
		"  APP  ":      App,
		"app-xwayland": App,
		"system":       System,
		" SYSTEM ":     System,
		"unrecognized": App,
		"\tAppX11\n":   App,
	}
	for input, want := range cases {
		if got := Normalize(input); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", input, got, want)
		}
	}
	if Default("linux") != System || Default("windows") != App || Default("darwin") != App {
		t.Fatal("unexpected defaults")
	}
	if !IsApp(App) || !IsApp(AppX11) || IsApp(System) || IsApp("other") {
		t.Fatal("IsApp mismatch")
	}
}

func writeSettingsDB(t *testing.T, path, bucket, key, value string) {
	t.Helper()
	db, err := bolt.Open(path, 0600, &bolt.Options{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	err = db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists([]byte(bucket))
		if err != nil {
			return err
		}
		return b.Put([]byte(key), []byte(value))
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestReadStartupCov(t *testing.T) {
	dir := t.TempDir()
	// Missing database file returns the platform default.
	if got := ReadStartup(filepath.Join(dir, "missing.db"), "workspace", "settings", "windows"); got != App {
		t.Fatalf("missing db = %q", got)
	}
	if got := ReadStartup(filepath.Join(dir, "missing.db"), "workspace", "settings", "linux"); got != System {
		t.Fatalf("missing db linux = %q", got)
	}

	// Valid settings stored under the bucket/key.
	path := filepath.Join(dir, "settings.db")
	writeSettingsDB(t, path, "workspace", "settings", `{"version":13,"appearance":{"windowChrome":"system"}}`)
	if got := ReadStartup(path, "workspace", "settings", "windows"); got != System {
		t.Fatalf("stored system = %q", got)
	}
	if got := ReadStartup(path, "workspace", "settings", "linux"); got != System {
		t.Fatalf("stored system linux = %q", got)
	}

	// Missing bucket/key returns default.
	if got := ReadStartup(path, "other", "settings", "windows"); got != App {
		t.Fatalf("missing bucket = %q", got)
	}
	if got := ReadStartup(path, "workspace", "missing", "linux"); got != System {
		t.Fatalf("missing key linux = %q", got)
	}

	// Corrupt database file returns default instead of failing.
	corrupt := filepath.Join(dir, "corrupt.db")
	if err := os.WriteFile(corrupt, []byte("not a bbolt database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ReadStartup(corrupt, "workspace", "settings", "windows"); got != App {
		t.Fatalf("corrupt db = %q", got)
	}
}
