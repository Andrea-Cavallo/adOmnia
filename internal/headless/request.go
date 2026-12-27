// Package headless runs adOmnia requests without the UI: the pm.* script subset, auth
// (OAuth2 token grants, AWS4 signing, vault references) and the request pipeline shared by
// `adomnia run`, `adomnia stress` and the load testing engine.
package headless

import (
	"context"
	"encoding/json/v2"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

// Sender performs one HTTP call and returns the response with the latency it measured.
type Sender func(ctx context.Context, req httpexec.HTTPExecRequest) (httpexec.HTTPExecResponse, time.Duration)

// SecretResolveErrorCode is the stable transport error code used when linked
// secret expansion fails before a request can be sent.
const SecretResolveErrorCode = "SECRET_RESOLVE_ERR"

// RequestMarkerResolver expands linked secrets in a saved request before auth
// preparation and payload validation. Implementations must honor ctx.
type RequestMarkerResolver func(ctx context.Context, req *requestcontract.Request, vars map[string]string) error

// MarkerHooks is the process-wide composition-root seam for headless runners.
// Install it once before starting CLI or load-test workers. ResolveRequest runs
// before payload construction, ResolvePayload runs after transport adjustments,
// and Redact masks values in returned errors and responses. Hook implementations
// must be safe for concurrent use and must not log resolved values.
type MarkerHooks struct {
	ResolveRequest RequestMarkerResolver
	ResolvePayload func(*httpexec.HTTPExecRequest) error
	Redact         func(string) string
}

var defaultMarkerHookState struct {
	sync.RWMutex
	hooks MarkerHooks
}

// SetMarkerHooks installs the process-wide headless resolver hooks and returns
// the previous hooks so a composition root or test can restore them.
func SetMarkerHooks(hooks MarkerHooks) (previous MarkerHooks) {
	defaultMarkerHookState.Lock()
	previous = defaultMarkerHookState.hooks
	defaultMarkerHookState.hooks = hooks
	defaultMarkerHookState.Unlock()
	return previous
}

func currentMarkerHooks() MarkerHooks {
	defaultMarkerHookState.RLock()
	defer defaultMarkerHookState.RUnlock()
	return defaultMarkerHookState.hooks
}

// Options tunes Execute. The zero value sends with httpexec.Execute.
type Options struct {
	JarID string // cookie jar shared by the requests of one iteration
	Send  Sender
	// Adjust edits the built payload before it is sent (transport settings of the app).
	Adjust func(*httpexec.HTTPExecRequest)
	// ResolveRequestMarkers runs before auth and payload construction. Use this
	// hook for markers in saved request fields, which BuildHTTPPayload would
	// otherwise reject as unresolved variables.
	ResolveRequestMarkers RequestMarkerResolver
	// ResolvePayloadMarkers replaces {{adomniaRef:...}} secret markers in the built
	// payload after Adjust and before signing or sending. It is intended for
	// payload-level callers and markers introduced by Adjust.
	ResolvePayloadMarkers func(*httpexec.HTTPExecRequest) error
	// Redact masks resolved values in returned errors and responses. It runs
	// after scripts and assertions, so it does not change request behavior.
	Redact func(string) string
	// Validate runs after the scripts and before the assertions; a non-empty message fails.
	Validate func(httpexec.HTTPExecResponse) string
}

// Result is one request through the pipeline. Sent is false when it failed or was skipped
// before reaching the network (script, auth, unresolved URL): it then has no latency.
type Result struct {
	Response httpexec.HTTPExecResponse
	Latency  time.Duration
	Sent     bool
	Skipped  string // why the request was not sent although nothing failed
	Error    string // first failure, empty when the request passed
}

// Execute runs pre-request script, auth, payload build, AWS4 signing, the call, post and test
// scripts, Validate and the assertions, in that order. vars is updated by the scripts.
func Execute(ctx context.Context, req requestcontract.Request, vars map[string]string, opts Options) (out Result) {
	hooks := currentMarkerHooks()
	if opts.ResolveRequestMarkers == nil {
		opts.ResolveRequestMarkers = hooks.ResolveRequest
	}
	if opts.ResolvePayloadMarkers == nil {
		opts.ResolvePayloadMarkers = hooks.ResolvePayload
	}
	if opts.Redact == nil {
		opts.Redact = hooks.Redact
	}
	defer func() { redactResult(&out, opts.Redact) }()
	if _, err := RunScript(req.Scripts.Pre, vars, nil); err != nil {
		return Result{Error: err.Error()}
	}
	if opts.ResolveRequestMarkers != nil {
		if err := opts.ResolveRequestMarkers(ctx, &req, vars); err != nil {
			return secretResolutionResult(err)
		}
	}
	originalAuth := req.Auth
	prepared, err := PrepareAuth(req, vars)
	if err != nil {
		return Result{Error: err.Error()}
	}
	payload, skip, err := requestcontract.BuildHTTPPayload(prepared, requestcontract.Options{Vars: vars, DefaultTime: 30000})
	if skip != "" {
		return Result{Skipped: skip}
	}
	if err != nil {
		return Result{Error: err.Error()}
	}
	if opts.Adjust != nil {
		opts.Adjust(&payload)
	}
	if opts.ResolvePayloadMarkers != nil {
		if err := opts.ResolvePayloadMarkers(&payload); err != nil {
			return secretResolutionResult(err)
		}
	}
	if originalAuth.Type == "aws4" {
		// Signed last: the signature covers the final URL, headers and body.
		if err := ApplyAWS4(&payload, originalAuth, vars, time.Now()); err != nil {
			return Result{Error: err.Error()}
		}
	}
	payload.CookieJarID = opts.JarID
	send := opts.Send
	if send == nil {
		send = executeOnce
	}
	resp, latency := send(ctx, payload)
	out = Result{Response: resp, Latency: latency, Sent: true}
	if resp.Error != nil {
		out.Error = resp.Error.Message
		return out
	}
	if _, err := RunScript(req.Scripts.Post, vars, &resp); err != nil {
		out.Error = err.Error()
		return out
	}
	if _, err := RunScript(req.Scripts.Tests, vars, &resp); err != nil {
		out.Error = err.Error()
		return out
	}
	if opts.Validate != nil {
		if message := opts.Validate(resp); message != "" {
			out.Error = message
			return out
		}
	}
	if message := requestcontract.EvaluateAssertions(req.Assertions, resp); message != "" {
		out.Error = message
	}
	return out
}

func redactResult(result *Result, redact func(string) string) {
	if redact == nil {
		return
	}
	result.Error = redactText(result.Error, redact)
	result.Skipped = redactText(result.Skipped, redact)
	RedactHTTPResponse(&result.Response, redact)
}

// RedactHTTPResponse masks secret values in a response without mutating the
// sender's header map or error pointer. Batch composition roots can apply the
// same redaction to every item after execution.
func RedactHTTPResponse(response *httpexec.HTTPExecResponse, redact func(string) string) {
	if response == nil || redact == nil {
		return
	}
	response.Body = redactText(response.Body, redact)
	response.BodyBase64 = redactText(response.BodyBase64, redact)
	response.StatusText = redactText(response.StatusText, redact)
	response.ContentType = redactText(response.ContentType, redact)
	if len(response.Headers) > 0 {
		headers := make(map[string]string, len(response.Headers))
		for name, value := range response.Headers {
			headers[name] = redactText(value, redact)
		}
		response.Headers = headers
	}
	if response.Error != nil {
		errorCopy := *response.Error
		errorCopy.Message = redactText(errorCopy.Message, redact)
		response.Error = &errorCopy
	}
}

func redactText(text string, redact func(string) string) string {
	if text == "" {
		return text
	}
	return redact(text)
}

func secretResolutionResult(err error) Result {
	message := err.Error()
	return Result{
		Response: httpexec.HTTPExecResponse{Error: &httpexec.HTTPExecError{Code: SecretResolveErrorCode, Message: message}},
		Error:    message,
	}
}

// executeOnce is the plain transport: a new connection per call, like Send in the app.
func executeOnce(_ context.Context, req httpexec.HTTPExecRequest) (httpexec.HTTPExecResponse, time.Duration) {
	started := time.Now()
	raw := httpexec.Execute(mustJSON(req))
	latency := time.Since(started)
	var resp httpexec.HTTPExecResponse
	if err := json.Unmarshal([]byte(raw), &resp); err != nil {
		resp = httpexec.HTTPExecResponse{Error: &httpexec.HTTPExecError{Code: "DECODE_ERR", Message: err.Error()}}
	}
	return resp, latency
}

func mustJSON(v any) string {
	data, err := jsonutil.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(data)
}
