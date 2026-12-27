package oassync

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// FetchSource reads a file or URL source. Root resolves relative file paths;
// URL sources retain FetchURL's network policy, timeout, redirect, size and
// pin-verification behavior. File pins are rejected because files have no
// trusted revision metadata.
func FetchSource(ctx context.Context, root string, source Source, options FetchOptions) (SourceDocument, error) {
	if ctx == nil {
		return SourceDocument{}, errors.New("the spec fetch context is nil")
	}
	if err := source.Validate(); err != nil {
		return SourceDocument{}, err
	}
	if source.Kind == SourceKindURL {
		return FetchURL(ctx, source, options)
	}
	if source.Kind != SourceKindFile {
		return SourceDocument{}, fmt.Errorf("unsupported spec source kind %q", source.Kind)
	}
	if strings.TrimSpace(source.PinnedVersion) != "" {
		return SourceDocument{}, fmt.Errorf("%w: file sources do not supply revision metadata", ErrPinnedVersionUnverified)
	}
	result := ReadSourceFile(root, source.Location)
	if result.Error != "" {
		return SourceDocument{}, errors.New(result.Error)
	}
	if !result.Exists {
		return SourceDocument{}, fmt.Errorf("the spec source %s does not exist", source.Location)
	}
	return SourceDocument{Content: result.Content, Location: result.Path}, nil
}
