// Package connections contains adOmnia's saved AI connection metadata, OS
// keyring credential boundary, model catalog/discovery helpers, and portable
// OpenAI and Anthropic codecs. Records use the bbolt "aiconnections" bucket;
// credentials never use that bucket.
//
// ConnectionInfo and SupportedMetadata are credential-free. Store.Credential is
// the sole server-side key accessor for execution and must never be exposed through
// a Wails DTO. NewCatalogHTTPClient is deliberately limited to catalog and
// discovery calls; saved-request completion uses requests.NewCompletionHTTPClient.
// RequestHeaders is shared by both network paths, and RedactKeys protects errors
// and provider output without serializing key material.
package connections
