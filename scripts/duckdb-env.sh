#!/usr/bin/env bash
# DuckDB build environment for adOmnia. Source it, then build or test as usual.
#
# On Windows the DuckDB library prebuilt for the Go driver does not link with the MSYS2 GCC,
# so this uses the MSYS2 UCRT64 package. Its DuckDB version must match the driver in go.mod
# (duckdb-go v2.5.5 = DuckDB 1.4.4). Linux and macOS use the prebuilt library.
#
# Windows prerequisites (one-time, from the MSYS2 shell):
#   pacman -S ucrt64/mingw-w64-ucrt-x86_64-gcc ucrt64/mingw-w64-ucrt-x86_64-duckdb
#
# Usage (Git Bash, MSYS2, Linux, macOS):
#   source scripts/duckdb-env.sh
#   go test ./internal/database
#   wails3 task build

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
    # POSIX form: the colon in C:/... would split the PATH entry and leave another gcc first.
    PATH="$(cygpath -u "$UCRT64_BIN"):$PATH"
    CGO_CFLAGS="-I$(cygpath -m "$UCRT64_INCLUDE")"
    CGO_LDFLAGS="-L$(cygpath -m "$UCRT64_LIB") \
-lduckdb_static -lcore_functions_extension -lparquet_extension \
-lduckdb_fastpforlib -lduckdb_fmt -lduckdb_fsst -lduckdb_hyperloglog \
-lduckdb_mbedtls -lduckdb_miniz -lduckdb_pg_query -lduckdb_re2 \
-lduckdb_skiplistlib -lduckdb_utf8proc -lduckdb_yyjson -lduckdb_zstd \
-lrstrtmgr -lstdc++ -lm -lws2_32 -lwsock32"
    export CC="gcc" CXX="g++" CGO_ENABLED=1
    export PATH CGO_CFLAGS CGO_LDFLAGS
    export EXTRA_BUILD_TAGS=",duckdb,duckdb_use_static_lib" # wails3 task build: -tags replaces GOFLAGS
    export GOFLAGS="${GOFLAGS:-} -tags=duckdb,duckdb_use_static_lib"
    echo "DuckDB environment ready (UCRT64 GCC + MSYS2 DuckDB static libraries)."
    ;;
  *)
    export CGO_ENABLED=1 EXTRA_BUILD_TAGS=",duckdb"
    export GOFLAGS="${GOFLAGS:-} -tags=duckdb"
    echo "DuckDB: using prebuilt driver libraries on $(go env GOOS)."
    ;;
esac
