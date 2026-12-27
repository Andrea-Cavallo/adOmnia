package secretproviders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

// MarkerResolver is the portable resolver surface needed by marker expansion.
// *secrets.Resolver implements it; tests and composition roots can provide a
// different implementation without changing request execution code.
type MarkerResolver interface {
	Config(workspaceID, providerID string) (secrets.Config, error)
	Resolve(ctx context.Context, workspaceID string, refs []secrets.Ref) (map[secrets.Ref]string, error)
}

type workspaceRefs struct {
	workspaceID string
	refs        []secrets.Ref
}

// ResolveTextMarkers replaces every valid {{adomniaRef:...}} marker in text.
// Any malformed marker, unknown provider, or resolution failure aborts the
// complete value so an unresolved marker can never be sent as a literal.
func ResolveTextMarkers(ctx context.Context, resolver MarkerResolver, workspaces []string, text string) (string, error) {
	return resolveText(ctx, resolver, workspaces, text)
}

func resolveText(ctx context.Context, resolver MarkerResolver, workspaces []string, text string) (string, error) {
	if !secrets.ContainsMarker(text) {
		return text, nil
	}
	if ctx == nil {
		return "", errors.New("secret resolution needs a context")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if resolver == nil {
		return "", errors.New("secret resolution needs a resolver")
	}
	refs, err := secrets.ParseMarkers(text)
	if err != nil {
		return "", err
	}
	groups, err := locateMarkerRefs(resolver, orderedWorkspaces(workspaces), uniqueRefs(refs))
	if err != nil {
		return "", err
	}
	values := make(map[secrets.Ref]string, len(refs))
	for _, group := range groups {
		resolved, err := resolver.Resolve(ctx, group.workspaceID, group.refs)
		if err != nil {
			return "", err
		}
		maps.Copy(values, resolved)
	}
	for _, ref := range refs {
		if _, ok := values[ref]; !ok {
			return "", fmt.Errorf("secret provider %q returned no value for %s", ref.Provider, ref.String())
		}
	}
	// Replace only markers from the original input. A secret value that itself
	// looks like a marker is opaque data and must not be resolved recursively.
	return secrets.ReplaceMarkers(text, values), nil
}

func uniqueRefs(refs []secrets.Ref) []secrets.Ref {
	seen := make(map[secrets.Ref]bool, len(refs))
	out := make([]secrets.Ref, 0, len(refs))
	for _, ref := range refs {
		if seen[ref] {
			continue
		}
		seen[ref] = true
		out = append(out, ref)
	}
	return out
}

func locateMarkerRefs(resolver MarkerResolver, workspaces []string, refs []secrets.Ref) ([]workspaceRefs, error) {
	groups := make([]workspaceRefs, 0, len(workspaces))
	groupIndexes := map[string]int{}
	for _, ref := range refs {
		placed := false
		for _, workspaceID := range workspaces {
			_, err := resolver.Config(workspaceID, ref.Provider)
			if err != nil {
				if secrets.KindOf(err) != secrets.KindInvalidRef {
					return nil, err
				}
				continue
			}
			index, ok := groupIndexes[workspaceID]
			if !ok {
				index = len(groups)
				groupIndexes[workspaceID] = index
				groups = append(groups, workspaceRefs{workspaceID: workspaceID})
			}
			groups[index].refs = append(groups[index].refs, ref)
			placed = true
			break
		}
		if !placed {
			return nil, fmt.Errorf("no secret provider %q in any workspace", ref.Provider)
		}
	}
	return groups, nil
}

func orderedWorkspaces(workspaces []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(workspaces)+1)
	for _, workspaceID := range workspaces {
		workspaceID = NormalizeWorkspace(workspaceID)
		if workspaceID == "default" || seen[workspaceID] {
			continue
		}
		seen[workspaceID] = true
		out = append(out, workspaceID)
	}
	return append([]string{"default"}, out...)
}

// ResolvePayloadMarkers resolves markers in an httpexec.HTTPExecRequest JSON
// payload. Unknown JSON fields are retained, and secret values are encoded as
// JSON strings rather than interpolated into raw JSON source.
func ResolvePayloadMarkers(ctx context.Context, resolver MarkerResolver, workspaces []string, payloadJSON string) (string, error) {
	if !secrets.ContainsMarker(payloadJSON) {
		return payloadJSON, nil
	}
	var originalFields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(payloadJSON), &originalFields); err != nil || originalFields == nil {
		return "", fmt.Errorf("cannot decode request payload as an object")
	}
	var payload httpexec.HTTPExecRequest
	if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
		return "", fmt.Errorf("cannot decode request payload: %w", err)
	}
	if err := ResolveHTTPRequestMarkers(ctx, resolver, workspaces, &payload); err != nil {
		return "", err
	}
	resolvedJSON, err := jsonutil.Marshal(payload)
	if err != nil {
		return "", err
	}
	return mergeResolvedPayloadFields(originalFields, resolvedJSON)
}

// ResolveHTTPRequestMarkers resolves markers in an already-built HTTP payload.
// It is the struct-sized counterpart of ResolvePayloadMarkers for batch and
// headless composition roots.
func ResolveHTTPRequestMarkers(ctx context.Context, resolver MarkerResolver, workspaces []string, payload *httpexec.HTTPExecRequest) error {
	if payload == nil {
		return errors.New("secret resolution needs an HTTP payload")
	}
	return resolvePayloadFields(ctx, resolver, workspaces, payload)
}

func resolvePayloadFields(ctx context.Context, resolver MarkerResolver, workspaces []string, payload *httpexec.HTTPExecRequest) error {
	var err error
	if payload.URL, err = resolveText(ctx, resolver, workspaces, payload.URL); err != nil {
		return fmt.Errorf("URL: %w", err)
	}
	headerNames := make([]string, 0, len(payload.Headers))
	for name := range payload.Headers {
		headerNames = append(headerNames, name)
	}
	sort.Strings(headerNames)
	for _, name := range headerNames {
		resolved, err := resolveText(ctx, resolver, workspaces, payload.Headers[name])
		if err != nil {
			return fmt.Errorf("header %s: %w", name, err)
		}
		payload.Headers[name] = resolved
	}
	if payload.Body, err = resolveText(ctx, resolver, workspaces, payload.Body); err != nil {
		return fmt.Errorf("body: %w", err)
	}
	if secrets.ContainsMarker(payload.BodyBase64) {
		return errors.New("bodyBase64: linked secret markers are not supported in binary bodies")
	}
	for _, field := range []struct {
		name   string
		target *string
	}{
		{name: "client certificate passphrase", target: &payload.ClientCertPassphrase},
		{name: "client certificate", target: &payload.ClientCertPEM},
	} {
		if *field.target, err = resolveText(ctx, resolver, workspaces, *field.target); err != nil {
			return fmt.Errorf("%s: %w", field.name, err)
		}
	}
	return nil
}

func mergeResolvedPayloadFields(original map[string]json.RawMessage, resolvedJSON []byte) (string, error) {
	var resolved map[string]json.RawMessage
	if err := json.Unmarshal(resolvedJSON, &resolved); err != nil {
		return "", fmt.Errorf("cannot encode resolved request payload: %w", err)
	}
	for name := range original {
		if value, ok := resolved[name]; ok {
			original[name] = value
		}
	}
	encoded, err := jsonutil.Marshal(original)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
