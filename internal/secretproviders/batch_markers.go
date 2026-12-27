package secretproviders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

// ResolveBatchMarkers resolves both ExecuteHTTPBatch input forms before any
// item is sent. A base request's body is left untouched when Bodies replaces it.
func ResolveBatchMarkers(ctx context.Context, resolver MarkerResolver, workspaces []string, batch *httpexec.BatchRequest) error {
	if batch == nil {
		return errors.New("secret resolution needs a batch")
	}
	if len(batch.Requests) > 0 && batch.Request != nil {
		return errors.New("send either requests or request+bodies, not both")
	}
	if len(batch.Requests) == 0 && batch.Request == nil {
		return errors.New("batch has no requests")
	}
	if len(batch.Requests) == 0 && len(batch.Bodies) == 0 {
		return errors.New("request needs at least one body")
	}
	for index := range batch.Requests {
		if err := ResolveHTTPRequestMarkers(ctx, resolver, workspaces, &batch.Requests[index]); err != nil {
			return fmt.Errorf("batch request %d: %w", index, err)
		}
	}
	if batch.Request != nil {
		base := *batch.Request
		base.Headers = maps.Clone(batch.Request.Headers)
		if len(batch.Bodies) > 0 {
			base.Body = ""
		}
		if err := ResolveHTTPRequestMarkers(ctx, resolver, workspaces, &base); err != nil {
			return fmt.Errorf("batch base request: %w", err)
		}
		base.Body = batch.Request.Body
		*batch.Request = base
		for index := range batch.Bodies {
			resolved, err := resolveText(ctx, resolver, workspaces, batch.Bodies[index])
			if err != nil {
				return fmt.Errorf("batch body %d: %w", index, err)
			}
			batch.Bodies[index] = resolved
		}
	}
	return nil
}

// ResolveBatchPayloadMarkers is the JSON-wire counterpart of ResolveBatchMarkers.
// Top-level extension fields are retained just as they are for single requests.
func ResolveBatchPayloadMarkers(ctx context.Context, resolver MarkerResolver, workspaces []string, batchJSON string) (string, error) {
	if !secrets.ContainsMarker(batchJSON) {
		return batchJSON, nil
	}
	var originalFields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(batchJSON), &originalFields); err != nil || originalFields == nil {
		return "", errors.New("cannot decode batch payload as an object")
	}
	var batch httpexec.BatchRequest
	if err := json.Unmarshal([]byte(batchJSON), &batch); err != nil {
		return "", fmt.Errorf("cannot decode batch payload: %w", err)
	}
	if err := ResolveBatchMarkers(ctx, resolver, workspaces, &batch); err != nil {
		return "", err
	}
	resolvedJSON, err := jsonutil.Marshal(batch)
	if err != nil {
		return "", err
	}
	return mergeResolvedPayloadFields(originalFields, resolvedJSON)
}
