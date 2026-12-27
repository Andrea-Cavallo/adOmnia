package requests

import (
	"context"
	"errors"
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/ai/connections"
)

// Bucket is the bbolt bucket holding saved AI request records. It is additive:
// the connections bucket and its records are never read or written here.
const Bucket = "airequests"

// Limit is the maximum number of saved AI requests.
const Limit = 100

// Size caps preserved from the reference execution path: the system prompt and
// each user message text are bounded before anything is sent.
const (
	maxSystemChars = 50000
	maxPromptChars = 200000
)

// Completion timeout bounds: a request with no explicit timeout gets
// defaultTimeoutSec, and no request may exceed maxTimeoutSec.
const (
	defaultTimeoutSec = 300
	maxTimeoutSec     = 600
)

// responseLimitBytes caps one provider answer body.
const responseLimitBytes = 8 << 20

// ErrNotFound is returned when no saved AI request has the given id.
var ErrNotFound = errors.New("this saved AI request no longer exists")

// ErrLimit is returned when saving a new request beyond Limit.
var ErrLimit = fmt.Errorf("you can keep up to %d saved AI requests; remove one to add another", Limit)

// Variable is one saved template variable of a request. Saved variables are
// plain values: secret values belong to the execution-time ResolutionScope and
// are never persisted.
type Variable struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}

// SavedRequest is a saved AI request: the additive record persisted in Bucket
// and the input of Runner.Complete. ConnectionID empty means the default
// connection; Model empty means the connection's model. Messages, Settings and
// Headers reuse the connections codecs' types so the wire shape stays the one
// the codecs consume. Streaming, OAuth and tools are rejected before execution.
type SavedRequest struct {
	ID           string                `json:"id"`
	Name         string                `json:"name"`
	ConnectionID string                `json:"connectionId,omitempty"`
	Provider     string                `json:"provider,omitempty"`
	Model        string                `json:"model,omitempty"`
	System       string                `json:"system,omitempty"`
	Messages     []connections.Message `json:"messages"`
	Settings     connections.Settings  `json:"settings"`
	Headers      []connections.Header  `json:"headers,omitempty"`
	Variables    []Variable            `json:"variables,omitempty"`
	TimeoutSec   int                   `json:"timeoutSec,omitempty"`

	// unsupportedFeature is set by DecodeSavedRequest when a legacy wire record
	// contains a feature this runner deliberately does not implement. It is
	// unexported so raw OAuth/tool payloads cannot be returned as DTOs.
	unsupportedFeature string
}

// ResolutionTarget identifies the shared environment scope requested by the
// composition root. Empty IDs have the parent resolver's default meaning.
type ResolutionTarget struct {
	WorkspaceID   string
	EnvironmentID string
}

// ValuesResolver resolves one server-side value map for a completion. The
// parent owns environment and secret-store access; renderers supply only the
// IDs in ResolutionTarget, never the returned values.
type ValuesResolver func(ctx context.Context, target ResolutionTarget) (map[string]string, error)

// ResolutionScope is the caller-supplied variable scope of one completion. It
// is a runtime input only: both fields are excluded from JSON and are never
// persisted or returned. Values overlay the request's saved variables; Secrets
// overlay both and are redacted from every result and error.
type ResolutionScope struct {
	Values  map[string]string `json:"-"`
	Secrets map[string]string `json:"-"`
}

// Completion is the outcome of one non-streaming execution. Blocks, Stop, Model
// and Usage come from the connections codecs' decoded response; Text joins the
// text blocks for callers that only need the answer.
type Completion struct {
	Blocks       []connections.Block `json:"blocks"`
	Text         string              `json:"text"`
	Stop         string              `json:"stop"`
	RawStop      string              `json:"rawStop,omitempty"`
	Model        string              `json:"model,omitempty"`
	Usage        connections.Usage   `json:"usage"`
	HasUsage     bool                `json:"hasUsage"`
	ConnectionID string              `json:"connectionId"`
	DurationMs   int64               `json:"durationMs"`
}
