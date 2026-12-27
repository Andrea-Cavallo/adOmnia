package secrets

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	markerPrefix = "{{adomniaRef:"
	markerSuffix = "}}"
)

var markerPattern = regexp.MustCompile(`\{\{adomniaRef:([A-Za-z0-9_-]+)\}\}`)

type Ref struct {
	Provider string `json:"p"`
	Path     string `json:"path"`
	Field    string `json:"f,omitempty"`
	Version  string `json:"v,omitempty"`
}

func (r Ref) Valid() bool {
	return strings.TrimSpace(r.Provider) != "" && strings.TrimSpace(r.Path) != ""
}

func (r Ref) String() string {
	out := r.Provider + ":" + r.Path
	if r.Field != "" {
		out += "#" + r.Field
	}
	if r.Version != "" {
		out += "@" + r.Version
	}
	return out
}

func Marker(ref Ref) string {
	encoded, _ := json.Marshal(ref)
	return markerPrefix + base64.RawURLEncoding.EncodeToString(encoded) + markerSuffix
}

func DecodeMarker(marker string) (Ref, error) {
	if !strings.HasPrefix(marker, markerPrefix) || !strings.HasSuffix(marker, markerSuffix) {
		return Ref{}, errors.New("not a linked secret marker")
	}
	return decodePayload(marker[len(markerPrefix) : len(marker)-len(markerSuffix)])
}

func decodePayload(payload string) (Ref, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return Ref{}, err
	}
	var ref Ref
	if err := json.Unmarshal(decoded, &ref); err != nil {
		return Ref{}, err
	}
	if !ref.Valid() {
		return Ref{}, errors.New("linked secret marker has no provider or path")
	}
	return ref, nil
}

func ContainsMarker(text string) bool {
	return strings.Contains(text, markerPrefix)
}

// ParseMarkers returns every linked-secret reference in text and rejects any
// marker-shaped input that is not a complete, valid marker. Callers that are
// about to send text must use this strict form instead of FindMarkers, which
// intentionally remains a best-effort inspection helper.
func ParseMarkers(text string) ([]Ref, error) {
	if !ContainsMarker(text) {
		return nil, nil
	}
	matches := markerPattern.FindAllStringIndex(text, -1)
	refs := make([]Ref, 0, len(matches))
	last := 0
	for _, match := range matches {
		if strings.Contains(text[last:match[0]], markerPrefix) {
			return nil, errors.New("invalid linked secret marker")
		}
		ref, err := DecodeMarker(text[match[0]:match[1]])
		if err != nil {
			return nil, fmt.Errorf("invalid linked secret marker: %w", err)
		}
		refs = append(refs, ref)
		last = match[1]
	}
	if strings.Contains(text[last:], markerPrefix) {
		return nil, errors.New("invalid linked secret marker")
	}
	return refs, nil
}

func FindMarkers(text string) []Ref {
	if !ContainsMarker(text) {
		return nil
	}
	var refs []Ref
	for _, match := range markerPattern.FindAllStringSubmatch(text, -1) {
		if ref, err := decodePayload(match[1]); err == nil {
			refs = append(refs, ref)
		}
	}
	return refs
}

func ReplaceMarkers(text string, values map[Ref]string) string {
	if !ContainsMarker(text) {
		return text
	}
	return markerPattern.ReplaceAllStringFunc(text, func(match string) string {
		ref, err := DecodeMarker(match)
		if err != nil {
			return match
		}
		if value, ok := values[ref]; ok {
			return value
		}
		return match
	})
}
