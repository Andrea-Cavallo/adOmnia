package main

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/oassync"
)

const oassyncFacadeTimeout = 35 * time.Second

// OASSync exposes the local OpenAPI and AsyncAPI synchronization core to Wails.
// The service is stateless: source descriptors and fetch credentials are
// supplied by the caller for each operation and are never persisted here.
type OASSync struct{}

// NewOASSync creates the stateless OpenAPI synchronization facade.
func NewOASSync() *OASSync { return &OASSync{} }

// FetchSource reads a file or URL source. sourceJSON uses oassync.Source and
// optionsJSON uses oassync.FetchOptions; root resolves relative file paths.
func (o *OASSync) FetchSource(root, sourceJSON, optionsJSON string) (string, error) {
	var source oassync.Source
	if err := decodeOASSyncJSON(sourceJSON, &source, "source"); err != nil {
		return "", err
	}
	var options oassync.FetchOptions
	if err := decodeOASSyncJSON(optionsJSON, &options, "fetch options"); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), oassyncFacadeTimeout)
	defer cancel()
	document, err := oassync.FetchSource(ctx, root, source, options)
	if err != nil {
		return "", err
	}
	return marshalOASSyncJSON(document)
}

// CheckDrift compares a source with its last-applied snapshot. requestJSON
// uses oassync.DriftRequest and optionsJSON uses oassync.FetchOptions.
func (o *OASSync) CheckDrift(requestJSON, optionsJSON string) (string, error) {
	var request oassync.DriftRequest
	if err := decodeOASSyncJSON(requestJSON, &request, "drift request"); err != nil {
		return "", err
	}
	var options oassync.FetchOptions
	if err := decodeOASSyncJSON(optionsJSON, &options, "fetch options"); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), oassyncFacadeTimeout)
	defer cancel()
	diff, err := oassync.CheckDrift(ctx, request, options)
	if err != nil {
		return "", err
	}
	return marshalOASSyncJSON(diff)
}

// CheckCollectionDrift adds adOmnia request-link findings to CheckDrift.
// collectionJSON uses collectionfs.Collection and is never written by this call.
func (o *OASSync) CheckCollectionDrift(requestJSON, collectionJSON, optionsJSON string) (string, error) {
	var request oassync.DriftRequest
	if err := decodeOASSyncJSON(requestJSON, &request, "drift request"); err != nil {
		return "", err
	}
	if strings.TrimSpace(collectionJSON) == "" {
		return "", fmt.Errorf("collection JSON required")
	}
	var collection collectionfs.Collection
	if err := decodeOASSyncJSON(collectionJSON, &collection, "collection"); err != nil {
		return "", err
	}
	var options oassync.FetchOptions
	if err := decodeOASSyncJSON(optionsJSON, &options, "fetch options"); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), oassyncFacadeTimeout)
	defer cancel()
	diff, err := oassync.CheckCollectionDrift(ctx, request, collection, options)
	if err != nil {
		return "", err
	}
	return marshalOASSyncJSON(diff)
}

// ListPinnedSnapshots returns local last-applied snapshot metadata below root.
func (o *OASSync) ListPinnedSnapshots(root string) (string, error) {
	snapshots, err := oassync.ListPinnedSnapshots(root)
	if err != nil {
		return "", err
	}
	return marshalOASSyncJSON(snapshots)
}

// ReadPinnedSnapshot reads one local last-applied snapshot. A missing snapshot
// returns a JSON result with exists=false rather than an operational error.
func (o *OASSync) ReadPinnedSnapshot(root, collectionDir string) (string, error) {
	snapshot, err := oassync.ReadPinnedSnapshot(root, collectionDir)
	if err != nil {
		return "", err
	}
	return marshalOASSyncJSON(snapshot)
}

// ApplyPinnedSnapshot validates and atomically applies reviewed spec content
// to the last-applied snapshot. Collection request projection remains with the
// caller so conflict review is not bypassed.
func (o *OASSync) ApplyPinnedSnapshot(root, collectionDir, content string) (string, error) {
	snapshot, err := oassync.ApplyPinnedSnapshot(root, collectionDir, content)
	if err != nil {
		return "", err
	}
	return marshalOASSyncJSON(snapshot)
}

// DeletePinnedSnapshot removes a local last-applied snapshot.
func (o *OASSync) DeletePinnedSnapshot(root, collectionDir string) error {
	return oassync.DeletePinnedSnapshot(root, collectionDir)
}

// OutlineAsyncAPI returns the structured AsyncAPI document outline as JSON.
func (o *OASSync) OutlineAsyncAPI(specText string) (string, error) {
	outline, err := oassync.OutlineAsyncAPI(specText)
	if err != nil {
		return "", err
	}
	return marshalOASSyncJSON(outline)
}

// ValidateAsyncAPI returns structural AsyncAPI findings and the outline as JSON.
func (o *OASSync) ValidateAsyncAPI(specText string) (string, error) {
	validation, err := oassync.ValidateAsyncAPI(specText)
	if err != nil {
		return "", err
	}
	return marshalOASSyncJSON(validation)
}

func decodeOASSyncJSON(data string, target any, label string) error {
	if strings.TrimSpace(data) == "" {
		data = "{}"
	}
	if err := json.Unmarshal([]byte(data), target); err != nil {
		return fmt.Errorf("invalid %s JSON: %w", label, err)
	}
	return nil
}

func marshalOASSyncJSON(value any) (string, error) {
	data, err := jsonutil.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("marshal OpenAPI sync response: %w", err)
	}
	return string(data), nil
}
