// Package requests stores saved AI requests in the bbolt "airequests" bucket
// through the standard storage helpers and runs them with Runner.Complete.
// SavedRequest keeps the established JSON shape; ResolutionScope and
// ValuesResolver are server-side composition contracts for shared environment
// and secret values.
//
// Credentials are obtained only through connections.Store.Credential. Neither
// ResolutionScope nor any completion DTO serializes key material. Literal,
// JSON-escaped and URL-escaped credentials are redacted from every result string and error.
// Auth-owned headers are rejected on save and stripped again at execution.
// Streaming, OAuth, request-auth overrides, HTTP overrides, unknown or mismatched
// providers, and tools fail before credential access or network I/O. OpenAI and Anthropic
// non-streaming response codecs are supported explicitly; unknown providers fail
// closed. Response size and completion timeouts are bounded, and Runner starts
// no goroutines.
package requests
