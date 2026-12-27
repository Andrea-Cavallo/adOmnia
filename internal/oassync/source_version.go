package oassync

import (
	"fmt"
	"net/http"
	"strings"
)

// responseSourceVersion reads revision metadata without confusing the
// OpenAPI document's own version field with the revision of the source.
// X-adOmnia-Spec-Version is preferred; X-Spec-Version and non-weak ETags are
// accepted for ordinary HTTP servers. Conflicting values never verify a pin.
func responseSourceVersion(header http.Header, pinned string) (string, error) {
	versions := map[string]bool{}
	add := func(value string) {
		if value = cleanSourceVersion(value); value != "" {
			versions[value] = true
		}
	}
	for _, name := range []string{SourceVersionHeader, "X-Spec-Version"} {
		for _, value := range header.Values(name) {
			add(value)
		}
	}
	for _, value := range header.Values("ETag") {
		if candidate, ok := strongSourceETag(value); ok {
			add(candidate)
		}
	}
	pinned = cleanSourceVersion(pinned)
	if pinned == "" {
		if len(versions) == 1 {
			for version := range versions {
				return version, nil
			}
		}
		return "", nil
	}
	if len(versions) == 0 {
		return "", fmt.Errorf("%w: provide %s, X-Spec-Version, or a non-weak ETag response header", ErrPinnedVersionUnverified, SourceVersionHeader)
	}
	if len(versions) > 1 {
		return "", fmt.Errorf("%w: response version headers disagree", ErrPinnedVersionUnverified)
	}
	for version := range versions {
		if version != pinned {
			return "", fmt.Errorf("%w: expected %q, source supplied %q", ErrPinnedVersionMismatch, pinned, version)
		}
		return version, nil
	}
	return "", fmt.Errorf("%w: no usable response version", ErrPinnedVersionUnverified)
}

func cleanSourceVersion(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		value = strings.TrimSpace(value[1 : len(value)-1])
	}
	return value
}

func strongSourceETag(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && strings.EqualFold(value[:2], "w/") {
		return "", false
	}
	return value, value != ""
}
