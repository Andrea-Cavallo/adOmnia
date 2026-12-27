package oassync

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// SourceKind is the kind of a spec Source.
type SourceKind string

const (
	// SourceKindFile reads the spec from a local file, resolved with
	// ResolveSourcePath (relative to a root, absolute, ~/ or file://).
	SourceKindFile SourceKind = "file"
	// SourceKindURL reads the spec from an http(s) address.
	SourceKindURL SourceKind = "url"
)

// SourceHeader is one explicit header sent when reading a URL source. Disabled
// rows stay in the fetch options but are not sent.
type SourceHeader struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}

// Source describes where an API specification is read from. PinnedVersion pins
// the exact revision to read (a version tag or commit); empty means the latest.
// URL fetches verify it from response metadata; file sources cannot verify it.
// The git cache that acts on a revision is outside this package. Headers and
// the TLS exception belong to FetchOptions so this descriptor stays comparable
// and its existing JSON shape remains unchanged.
type Source struct {
	Kind          SourceKind `json:"kind"`
	Location      string     `json:"location"`
	PinnedVersion string     `json:"pinnedVersion,omitempty"`
}

// Redacted returns a copy safe to show in diagnostics. Credentials in the
// location are replaced, while the request descriptor itself is not modified.
func (s Source) Redacted() Source {
	out := s
	out.Location = redactSourceLocation(s.Location)
	return out
}

// Validate checks the descriptor at the boundary: a known kind, a non-empty
// location and, for URL sources, an http(s) address with a host.
func (s Source) Validate() error {
	location := strings.TrimSpace(s.Location)
	if location == "" {
		return errors.New("the spec source location is empty")
	}
	switch s.Kind {
	case SourceKindFile:
		return nil
	case SourceKindURL:
		parsed, err := url.Parse(location)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return fmt.Errorf("the spec URL %q is not an http(s) address", redactSourceLocation(location))
		}
		return nil
	default:
		return fmt.Errorf("unsupported spec source kind %q (only file and url are described so far)", s.Kind)
	}
}
