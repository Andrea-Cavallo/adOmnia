// Package oassync keeps API specifications comparable with the collections
// built from them. It parses OpenAPI, Swagger and AsyncAPI documents, diffs
// operations, maps servers, and reads AsyncAPI channels and payloads.
//
// Source describes a file or URL. FetchSource handles both kinds, while
// FetchURL retains the bounded, netpolicy-aware HTTP transport. CheckDrift
// compares the current source with the last-applied snapshot;
// CheckCollectionDrift adds request-link findings without a second fetch.
//
// LastAppliedSpec helpers own collectionDir/openapi/spec.json. PinnedSnapshot
// adds bounded local discovery, read and atomic apply DTOs. Collection-source
// helpers map adOmnia collections without changing collectionfs. AsyncAPI
// outline and structural validation helpers expose document-level DTOs.
package oassync
