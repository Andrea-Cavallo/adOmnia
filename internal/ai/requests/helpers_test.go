package requests

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"testing"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/storage"
	bolt "go.etcd.io/bbolt"
)

// openStorage opens a fresh process-global store for one test.
func openStorage(t *testing.T) {
	t.Helper()
	if err := storage.Open(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(storage.Close)
}

// wireRecord mirrors the connections package's record wire format so tests can
// seed saved connections without the OS keyring (connections.Store.Save would
// write real keys). The format is stable wire behavior: a change there fails
// these tests loudly.
type wireRecord struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Label   string `json:"label,omitempty"`
	BaseURL string `json:"baseUrl,omitempty"`
	Model   string `json:"model,omitempty"`
	Default bool   `json:"default,omitempty"`
}

// connectionsRecordsKey is the connections package's record key, repeated here
// because it is unexported there.
const connectionsRecordsKey = "connections"

// seedConnections writes saved connection records straight into the
// connections bucket.
func seedConnections(t *testing.T, records ...wireRecord) {
	t.Helper()
	data, err := jsonutil.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Put(connections.Bucket, connectionsRecordsKey, data); err != nil {
		t.Fatal(err)
	}
}

// newTestRunner returns a Runner whose server-side credential accessor is
// replaced with a fake: key == "" simulates a credential miss.
func newTestRunner(client *http.Client, key string) *Runner {
	runner := NewRunner(connections.NewStore(), client)
	runner.credentialFor = func(string) (string, error) {
		if key == "" {
			return "", connections.ErrCredentialNotFound
		}
		return key, nil
	}
	return runner
}

// capturedRequest is what a test server saw, handed to the test goroutine
// through a channel so the race detector sees a clean happens-before edge.
type capturedRequest struct {
	path   string
	header http.Header
	body   []byte
}

// captureHandler returns a handler that records the request into captured
// (buffered, never blocks) and answers with response.
func captureHandler(captured chan<- capturedRequest, response []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		captured <- capturedRequest{path: r.URL.Path, header: r.Header.Clone(), body: body}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(response)
	}
}

// decodeBody parses a captured request body.
func decodeBody(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("request body is not valid JSON: %v\n%s", err, raw)
	}
	return parsed
}

// rawBucket reads one raw value straight from bbolt, for assertions on what
// actually hit disk.
func rawBucket(t *testing.T, bucket, key string) []byte {
	t.Helper()
	db := storage.DB()
	if db == nil {
		t.Fatal("storage not initialized")
	}
	var raw []byte
	err := db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		if b == nil {
			return nil
		}
		raw = append([]byte(nil), b.Get([]byte(key))...)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
