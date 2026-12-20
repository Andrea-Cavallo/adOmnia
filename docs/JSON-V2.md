# JSON marshaling (`encoding/json/v2`)

adOmnia marshals most backend JSON with Go's `encoding/json/v2`. This page records where v2 is the default, where v1 remains, and why a contributor should not mix the two casually.

The application requires the Go version in [`go.mod`](../go.mod) (currently 1.27.5). That toolchain ships `encoding/json/v2` and `encoding/json/jsontext`.

## Default

New Go code should import `encoding/json/v2` unless it sits on one of the v1 seams below. Shared helpers live in `internal/jsonutil`.

v2 is the path used by load-test presets, Kafka admin/browse/produce, Docker Lab, plugin manifests and hooks, themes, and a large share of `internal/` packages.

## Where v1 remains

Some packages still import the original `encoding/json` as `jsonv1`. Typical reasons:

| Area | Why v1 stays |
| --- | --- |
| Language servers and DAP (`internal/ide/langserver`, `internal/ide/dap`) | Protocol payloads and `json.RawMessage` round-trips that must match the language-server / debug-adapter wire format |
| Browser / CDP (`internal/browser`) | Chrome DevTools Protocol messages |
| Database result shaping (`internal/database`) | Driver values, Elasticsearch hits, and tests that assert v1 number and byte behaviour |
| Storage (`internal/storage`) | Existing bbolt records written by earlier versions |
| Plugins sandbox and some tests | Isolation from the host marshaler, or fixtures captured with v1 |
| Collaboration, milk, OAS lint/contract, request contract | Protocol or persisted shapes that have not been migrated yet |

A file may import both: v2 for adOmnia's own structs, v1 when it must preserve a foreign or historical encoding.

## Behaviour to keep in mind

- Do not assume v1 and v2 emit identical bytes for every Go value. Tests that freeze a JSON contract should use the same package the production path uses.
- `json.RawMessage` and streaming tokens still need a deliberate choice of marshaler at the boundary.
- Persisted workspace, settings, and `.adomnia` files stay backward compatible. A marshaler change that rewrites stored JSON needs a loader migration, not a silent format break.
- Frontend TypeScript continues to use `JSON.parse` / `JSON.stringify`. This page is about the Go backend.

## Related

- [Go coding rules](architecture/go-coding-rules.md)
- [Architecture](ARCHITECTURE.md)
- [Documentation hub](README.md)
