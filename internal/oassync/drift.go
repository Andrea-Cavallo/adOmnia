package oassync

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
)

// DriftRequest identifies the stored base snapshot and the source to compare
// with it. Root is used for relative file sources and snapshot display paths;
// CollectionDir is the collection folder containing openapi/spec.json.
type DriftRequest struct {
	Root          string `json:"root"`
	CollectionDir string `json:"collectionDir"`
	Collection    string `json:"collection"`
	Source        Source `json:"source"`
}

// CheckDrift reads the last-applied snapshot and the current source, parses
// both, and returns their SpecDiff with collection and effective source
// metadata filled in. It never writes the snapshot or changes collection
// requests. File and URL sources share FetchSource's caps and pin checks.
func CheckDrift(ctx context.Context, request DriftRequest, options FetchOptions) (SpecDiff, error) {
	evaluation, err := evaluateDrift(ctx, request, options)
	if err != nil {
		return SpecDiff{}, err
	}
	return evaluation.diff, nil
}

// CheckCollectionDrift also reports collection requests that no longer link to
// an operation. The current document comes from the same evaluation as the
// diff, so a URL source is fetched only once. Unlinked findings are informational
// and do not change SpecDiff.InSync.
func CheckCollectionDrift(ctx context.Context, request DriftRequest, collection collectionfs.Collection, options FetchOptions) (SpecDiff, error) {
	evaluation, err := evaluateDrift(ctx, request, options)
	if err != nil {
		return SpecDiff{}, err
	}
	unlinked, err := UnlinkedCollectionRequests(collection, evaluation.current)
	if err != nil {
		return SpecDiff{}, fmt.Errorf("mapping collection requests: %w", err)
	}
	evaluation.diff.Unlinked = unlinked
	return evaluation.diff, nil
}

type driftEvaluation struct {
	diff    SpecDiff
	current map[string]any
}

func evaluateDrift(ctx context.Context, request DriftRequest, options FetchOptions) (driftEvaluation, error) {
	if ctx == nil {
		return driftEvaluation{}, errors.New("the spec drift context is nil")
	}
	if err := request.Source.Validate(); err != nil {
		return driftEvaluation{}, err
	}
	if strings.TrimSpace(request.CollectionDir) == "" {
		return driftEvaluation{}, errors.New("the collection directory is empty")
	}
	if request.Source.Kind == SourceKindFile && strings.TrimSpace(request.Source.PinnedVersion) != "" {
		return driftEvaluation{}, fmt.Errorf("%w: file sources do not supply revision metadata", ErrPinnedVersionUnverified)
	}
	base := ReadLastAppliedSpec(request.Root, request.CollectionDir)
	if base.Error != "" {
		return driftEvaluation{}, fmt.Errorf("reading base spec snapshot: %s", base.Error)
	}
	if !base.Exists {
		return driftEvaluation{}, fmt.Errorf("collection %q has not been synced yet: base snapshot %s is missing", request.Collection, base.Path)
	}
	baseDocument, err := ParseSpec(base.Content)
	if err != nil {
		return driftEvaluation{}, fmt.Errorf("parsing base spec snapshot %s: %w", base.Path, err)
	}
	current, err := readDriftSource(ctx, request, options)
	if err != nil {
		return driftEvaluation{}, err
	}
	currentDocument, err := ParseSpec(current.Content)
	if err != nil {
		return driftEvaluation{}, fmt.Errorf("parsing current spec %s: %w", current.Location, err)
	}
	diff, err := CompareSpecDocuments(baseDocument, currentDocument)
	if err != nil {
		return driftEvaluation{}, fmt.Errorf("comparing spec snapshots: %w", err)
	}
	diff.Collection = request.Collection
	diff.Source = current.Location
	return driftEvaluation{diff: diff, current: currentDocument}, nil
}

func readDriftSource(ctx context.Context, request DriftRequest, options FetchOptions) (SourceDocument, error) {
	return FetchSource(ctx, request.Root, request.Source, options)
}
