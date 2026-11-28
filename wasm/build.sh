#!/bin/bash

# build.sh builds wasm/sqlite3.wasm from the SQLite amalgamation and xo.c with
# zig. The module is committed, so nobody needs zig to use the package. Run
# this after a change to xo.c, to a flag below, or to the SQLite release.
#
# The amalgamation is downloaded once into $SQLITE3WASM_CACHE, which defaults
# to $XDG_CACHE_HOME/sqlite3wasm, and checked against its SHA3-256. Set
# SQLITE3WASM_SRC to a directory that holds sqlite3.c and sqlite3.h to use a
# copy that is already on disk. See docs/WASM.md.

set -euo pipefail

SRC=$(realpath "$(dirname "${BASH_SOURCE[0]}")")

# The SQLite release. Change all three together. The hash is the SHA3-256 of
# the zip file that sqlite.org lists on its download page.
SQLITE_VERSION=3540100
SQLITE_YEAR=2026
SQLITE_SHA3=

CACHE=${SQLITE3WASM_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/sqlite3wasm}

if [ -z "${SQLITE3WASM_SRC:-}" ]; then
  NAME=sqlite-amalgamation-$SQLITE_VERSION
  SQLITE3WASM_SRC=$CACHE/$NAME
  if [ ! -f "$SQLITE3WASM_SRC/sqlite3.c" ]; then
    mkdir -p "$CACHE"
    ZIP=$CACHE/$NAME.zip
    curl -fsSL -o "$ZIP" "https://sqlite.org/$SQLITE_YEAR/$NAME.zip"
    if [ -n "$SQLITE_SHA3" ]; then
      echo "$SQLITE_SHA3  $ZIP" | sha3sum -a 256 -c -
    else
      echo "build.sh: SQLITE_SHA3 is empty, so the download is not checked" >&2
    fi
    (cd "$CACHE" && unzip -oq "$ZIP")
  fi
fi

# Every flag is explained in docs/WASM.md. Keep the two lists in step.
FLAGS=(
  -DSQLITE_OS_OTHER=1
  -DSQLITE_THREADSAFE=0
  -DSQLITE_TEMP_STORE=3
  -DSQLITE_OMIT_LOAD_EXTENSION=1
  -DSQLITE_OMIT_SHARED_CACHE=1
  -DSQLITE_OMIT_DEPRECATED=1
  -DSQLITE_OMIT_UTF16=1
  -DSQLITE_DEFAULT_MEMSTATUS=0
  -DSQLITE_DEFAULT_FOREIGN_KEYS=1
  -DSQLITE_DQS=0
  -DSQLITE_LIKE_DOESNT_MATCH_BLOBS=1
  -DSQLITE_MAX_EXPR_DEPTH=0
  -DSQLITE_USE_ALLOCA=1
  -DSQLITE_ENABLE_MATH_FUNCTIONS=1
  -DSQLITE_ENABLE_FTS5=1
  -DSQLITE_ENABLE_RTREE=1
  -DSQLITE_ENABLE_GEOPOLY=1
  -DSQLITE_ENABLE_DBSTAT_VTAB=1
  -DSQLITE_ENABLE_STMTVTAB=1
  -DSQLITE_ENABLE_BYTECODE_VTAB=1
  -DSQLITE_ENABLE_COLUMN_METADATA=1
  -DSQLITE_ENABLE_PERCENTILE=1
  -DSQLITE_OMIT_LOCALTIME=1
)

# The functions of the C interface that the Go side calls by name, besides
# the ones that xo.c marks with XO_EXPORT. Keep this list in step with the
# names in module.go.
EXPORTS=(
  malloc free strlen
  sqlite3_libversion
  sqlite3_open_v2 sqlite3_close_v2
  sqlite3_errmsg sqlite3_extended_errcode sqlite3_errstr
  sqlite3_prepare_v3 sqlite3_finalize sqlite3_reset sqlite3_clear_bindings
  sqlite3_bind_parameter_count sqlite3_column_count
  sqlite3_get_autocommit sqlite3_stmt_readonly
  sqlite3_free
)

LINK=(-Wl,--no-entry -mexec-model=reactor)
for e in "${EXPORTS[@]}"; do
  LINK+=("-Wl,--export=$e")
done

OUT=$SRC/sqlite3.wasm
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

(set -x
zig cc \
  -target wasm32-wasi \
  -O2 \
  -mbulk-memory \
  -mnontrapping-fptoint \
  -msign-ext \
  -mmutable-globals \
  -I "$SQLITE3WASM_SRC" \
  "${FLAGS[@]}" \
  "${LINK[@]}" \
  -o "$TMP/sqlite3.wasm" \
  "$SQLITE3WASM_SRC/sqlite3.c" \
  "$SRC/xo.c"
wasm-opt -O2 --strip-debug --strip-producers \
  --enable-bulk-memory --enable-nontrapping-float-to-int \
  --enable-sign-ext --enable-mutable-globals \
  -o "$OUT" "$TMP/sqlite3.wasm"
)

ls -l "$OUT"
