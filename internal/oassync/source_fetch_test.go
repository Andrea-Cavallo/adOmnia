package oassync

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFetchSourceReadsAFileWithTheExistingCaps(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "openapi.yaml")
	if err := os.WriteFile(path, []byte(fetchTestDocument), 0o600); err != nil {
		t.Fatal(err)
	}
	document, err := FetchSource(t.Context(), root, Source{Kind: SourceKindFile, Location: "openapi.yaml"}, FetchOptions{})
	if err != nil {
		t.Fatalf("FetchSource: %v", err)
	}
	if document.Content != fetchTestDocument || document.Location != path {
		t.Fatalf("document = %+v", document)
	}
	_, err = FetchSource(t.Context(), root, Source{Kind: SourceKindFile, Location: "openapi.yaml", PinnedVersion: "v1"}, FetchOptions{})
	if !errors.Is(err, ErrPinnedVersionUnverified) {
		t.Fatalf("file pin error = %v", err)
	}
}
