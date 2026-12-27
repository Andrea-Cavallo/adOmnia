package connections

import (
	"encoding/json/v2"
	"errors"
	"net/url"
	"strings"
)

// Connection kinds, identical to the wire values so saved payloads and
// frontend contracts stay compatible.
const (
	KindOpenRouter = "openrouter"
	KindRouterAI   = "routerai"
	KindAnthropic  = "anthropic"
	KindOpenAI     = "openai"
	KindCompatible = "compatible"
	KindLocal      = "local"
)

// Wire providers a connection resolves to.
const (
	ProviderOpenAI    = "openai"
	ProviderAnthropic = "anthropic"
)

// Well-known API bases of the cloud kinds.
const (
	openRouterAPIBase = "https://openrouter.ai/api/v1"
	routerAIAPIBase   = "https://routerai.ru/api/v1"
	anthropicAPIBase  = "https://api.anthropic.com/v1"
	openAIAPIBase     = "https://api.openai.com/v1"
)

// ConnectionInfo is the saved-connection view surfaced to callers. It carries
// metadata only: HasKey reports keyring presence, and neither key hints nor
// key values ever leave this package.
type ConnectionInfo struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	BaseURL  string `json:"baseUrl"`
	Model    string `json:"model"`
	HasKey   bool   `json:"hasKey"`
	Default  bool   `json:"default"`
	Provider string `json:"provider"`
}

// KindMetadata describes one supported connection kind without credentials.
type KindMetadata struct {
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	BaseURL  string `json:"baseUrl,omitempty"`
	Provider string `json:"provider"`
	NeedsKey bool   `json:"needsKey"`
}

// Metadata describes the connection choices exposed by the server facade.
type Metadata struct {
	Kinds []KindMetadata `json:"kinds"`
	Limit int            `json:"limit"`
}

// SupportedMetadata returns stable, credential-free connection metadata.
func SupportedMetadata() Metadata {
	kinds := []string{KindOpenRouter, KindRouterAI, KindAnthropic, KindOpenAI, KindCompatible, KindLocal}
	out := Metadata{Kinds: make([]KindMetadata, 0, len(kinds)), Limit: Limit}
	for _, kind := range kinds {
		out.Kinds = append(out.Kinds, KindMetadata{
			Kind:     kind,
			Label:    LabelFor(kind),
			BaseURL:  BaseURLFor(kind),
			Provider: ProviderFor(kind),
			NeedsKey: NeedsKey(kind),
		})
	}
	return out
}

// ConnectionInput is the caller-supplied form for Store.Save. Key is
// write-only: the custom decoder accepts the established "key" input field,
// while json:"-" prevents every marshal path from emitting the credential.
type ConnectionInput struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Label   string `json:"label"`
	BaseURL string `json:"baseUrl"`
	Key     string `json:"-"`
	Model   string `json:"model"`
}

// UnmarshalJSON accepts the write-only key without making it marshalable.
// The separate wire shape keeps the credential boundary explicit at the edge.
func (i *ConnectionInput) UnmarshalJSON(data []byte) error {
	var wire struct {
		ID      string `json:"id"`
		Kind    string `json:"kind"`
		Label   string `json:"label"`
		BaseURL string `json:"baseUrl"`
		Key     string `json:"key"`
		Model   string `json:"model"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*i = ConnectionInput{ID: wire.ID, Kind: wire.Kind, Label: wire.Label, BaseURL: wire.BaseURL, Key: wire.Key, Model: wire.Model}
	return nil
}

// record is the bbolt value: metadata only, no key material.
type record struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Label   string `json:"label,omitempty"`
	BaseURL string `json:"baseUrl,omitempty"`
	Model   string `json:"model,omitempty"`
	Default bool   `json:"default,omitempty"`
}

// label returns the saved label or the kind's default name.
func (r record) label() string {
	if strings.TrimSpace(r.Label) != "" {
		return r.Label
	}
	return LabelFor(r.Kind)
}

// IsKnownKind reports whether kind is a supported connection kind.
func IsKnownKind(kind string) bool {
	switch kind {
	case KindOpenRouter, KindRouterAI, KindAnthropic, KindOpenAI, KindCompatible, KindLocal:
		return true
	}
	return false
}

// LabelFor is the display name of a kind when the user gave no label.
func LabelFor(kind string) string {
	switch kind {
	case KindOpenRouter:
		return "OpenRouter"
	case KindRouterAI:
		return "RouterAI"
	case KindAnthropic:
		return "Anthropic"
	case KindOpenAI:
		return "OpenAI"
	case KindLocal:
		return "Local model"
	}
	return "OpenAI-compatible"
}

// BaseURLFor is the well-known API base of a cloud kind, empty for the
// compatible and local kinds that need an explicit URL.
func BaseURLFor(kind string) string {
	switch kind {
	case KindOpenRouter:
		return openRouterAPIBase
	case KindRouterAI:
		return routerAIAPIBase
	case KindAnthropic:
		return anthropicAPIBase
	case KindOpenAI:
		return openAIAPIBase
	}
	return ""
}

// NeedsKey reports whether the kind cannot work without an API key.
func NeedsKey(kind string) bool {
	switch kind {
	case KindOpenRouter, KindRouterAI, KindAnthropic, KindOpenAI:
		return true
	}
	return false
}

// ProviderFor maps a kind to the wire provider its requests use.
func ProviderFor(kind string) string {
	if kind == KindAnthropic {
		return ProviderAnthropic
	}
	return ProviderOpenAI
}

// NormalizeBaseURL validates and canonicalizes a user-entered base URL: it
// trims whitespace and trailing slashes, requires an http(s) URL with a host,
// and strips the well-known endpoint suffixes so callers append their own.
func NormalizeBaseURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", errors.New("enter the base URL of the API")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", errors.New("the base URL is not an http or https URL")
	}
	if parsed.User != nil {
		return "", errors.New("the base URL must not contain credentials")
	}
	for _, suffix := range []string{"/chat/completions", "/messages", "/models"} {
		trimmed = strings.TrimSuffix(trimmed, suffix)
	}
	return trimmed, nil
}

// inherit keeps the saved value when an update leaves the input field empty.
func inherit(saved, input string) string {
	if trimmed := strings.TrimSpace(input); trimmed != "" {
		return trimmed
	}
	return saved
}
