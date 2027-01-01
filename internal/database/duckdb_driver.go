//go:build duckdb && cgo

package database

// The DuckDB driver links a native library through cgo, so only builds with -tags duckdb include it:
// CGO-free builds (the Remote SSH helper) and machines without a compatible gcc still compile.
import _ "github.com/duckdb/duckdb-go/v2"

const duckdbAvailable = true
