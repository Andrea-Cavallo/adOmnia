#!/usr/bin/env bash
# DuckDB build environment for adOmnia on Windows.
#
# The prebuilt DuckDB static libraries bundled with the Go driver are
# MSVC-compiled and do not link with MinGW GCC (missing UCRT and TLS symbols).
# Instead we link against the MSYS2 UCRT64 DuckDB package, which is compiled
# for the UCRT runtime with a compatible GCC.
#
# Prerequisites (one-time, from the MSYS2 shell):
#   pacman -S ucrt64/mingw-w64-ucrt-x86_64-gcc ucrt64/mingw-w64-ucrt-x86_64-duckdb
#
# Usage:
#   source scripts/duckdb-env.sh        # Git Bash / MSYS2
#   go build -tags duckdb,duckdb_use_static_lib ./...
#
# On Linux and macOS the prebuilt driver libraries work out of the box;
# this script is a no-op there (no build tag needed).

set -euo pipefail

MSYS2_ROOT="${MSYS2_ROOT:-C:/msys64}"
UCRT64_BIN="$MSYS2_ROOT/ucrt64/bin"
UCRT64_LIB="$MSYS2_ROOT/ucrt64/lib"
UCRT64_INCLUDE="$MSYS2_ROOT/ucrt64/include"

case "$(go env GOOS)" in
  windows)
    if [[ ! -f "$UCRT64_BIN/gcc.exe" ]]; then
      echo "error: UCRT64 GCC not found at $UCRT64_BIN/gcc.exe" >&2
      echo "install it with: pacman -S ucrt64/mingw-w64-ucrt-x86_64-gcc" >&2
      return 1 2>/dev/null || exit 1
    fi
    if [[ ! -f "$UCRT64_LIB/libduckdb_static.a" ]]; then
      echo "error: MSYS2 DuckDB not found at $UCRT64_LIB/libduckdb_static.a" >&2
      echo "install it with: pacman -S ucrt64/mingw-w64-ucrt-x86_64-duckdb" >&2
      return 1 2>/dev/null || exit 1
    fi
    export PATH="$UCRT64_BIN:$PATH"
    export CC="gcc"
    export CXX="g++"
    export CGO_ENABLED=1
    export CGO_CFLAGS="-I$(cygpath -m "$UCRT64_INCLUDE" 2>/dev/null || echo "$UCRT64_INCLUDE")"
    export CGO_LDFLAGS="-L$(cygpath -m "$UCRT64_LIB" 2>/dev/null || echo "$UCRT64_LIB") \
-lduckdb_static -lcore_functions_extension -lparquet_extension \
-lduckdb_fastpforlib -lduckdb_fmt -lduckdb_fsst -lduckdb_hyperloglog \
-lduckdb_mbedtls -lduckdb_miniz -lduckdb_pg_query -lduckdb_re2 \
-lduckdb_skiplistlib -lduckdb_utf8proc -lduckdb_yyjson -lduckdb_zstd \
-lrstrtmgr -lstdc++ -lm -lws2_32 -lwsock32"
    export GOFLAGS="${GOFLAGS:-} -tags=duckdb,duckdb_use_static_lib"
    echo "DuckDB environment ready (UCRT64 GCC + MSYS2 DuckDB static libraries)."
    ;;
  *)
    # Linux/macOS: the prebuilt driver libraries link fine, no extra setup.
    echo "DuckDB: using prebuilt driver libraries (no extra setup needed on $(go env GOOS))."
    ;;
esac
