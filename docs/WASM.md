# The WebAssembly module

`wasm/sqlite3.wasm` is SQLite and `wasm/xo.c`, built by `wasm/build.sh` with
zig. It is committed. `machine_wazero.go` embeds it with `go:embed`, and a
browser build fetches it from a URL (D10). This document says how it is built
and what it holds (D3).

## Building it

You need zig, `wasm-opt` from Binaryen, `curl`, `unzip`, and `sha3sum` or `openssl`. The
module was last built with zig 0.17.1. Run the script from any directory:

```bash
wasm/build.sh
```

The script downloads the SQLite amalgamation once into `$SQLITE3WASM_CACHE`,
which is `$XDG_CACHE_HOME/sqlite3wasm` when the variable is not set. If
`SQLITE3WASM_SRC` names a directory that holds `sqlite3.c` and `sqlite3.h`, the
script uses that copy and downloads nothing.

The release is in three variables at the top of the script:
`SQLITE_VERSION`, `SQLITE_YEAR` and `SQLITE_SHA3`. Change all three together.
`SQLITE_SHA3` is the SHA3-256 of the zip file, as the download page of
sqlite.org lists it. The script stops if the download does not match it.

The module in the repository is SQLite 3.55.0. The script built it from the
download.

After a build, write the SHA-256 of the new module into `moduleSHA256` in
`module.go`. `sha256sum wasm/sqlite3.wasm` prints it. Until then, every test
fails with `ErrChecksum`, because a browser build refuses a module that does
not match it (D10). Then run `go test ./...` and the browser tests of
`docs/TESTING.md`.

## The flags

| Flag | Why |
| --- | --- |
| `-target wasm32-wasi` | zig ships the C library of WASI for this target. SQLite needs its string and memory functions. |
| `-mbulk-memory`, `-mnontrapping-fptoint`, `-msign-ext`, `-mmutable-globals` | Every current browser and wazero have these, and they make the module smaller and faster. |
| `-mexec-model=reactor`, `-Wl,--no-entry` | The module is a library with no `main`. |
| `SQLITE_OS_OTHER=1` | No built in operating system layer. `xo.c` supplies the one layer. |
| `SQLITE_THREADSAFE=0` | One lock in Go serializes every call (D4). |
| `SQLITE_TEMP_STORE=3` | Every temporary file is in memory. |
| `SQLITE_OMIT_LOAD_EXTENSION`, `SQLITE_OMIT_SHARED_CACHE`, `SQLITE_OMIT_DEPRECATED`, `SQLITE_OMIT_UTF16` | Nothing here can use them. |
| `SQLITE_OMIT_LOCALTIME` | The module has no time zone. The `localtime` modifier is an error. |
| `SQLITE_DEFAULT_MEMSTATUS=0` | No memory statistics, which cost time on every allocation. |
| `SQLITE_DEFAULT_FOREIGN_KEYS=1` | Foreign keys are enforced unless a pragma turns them off. |
| `SQLITE_DQS=0` | A string in double quotes is an error, not a string. |
| `SQLITE_LIKE_DOESNT_MATCH_BLOBS`, `SQLITE_MAX_EXPR_DEPTH=0`, `SQLITE_USE_ALLOCA` | Smaller and faster, as sqlite.org recommends. |
| `SQLITE_ENABLE_MATH_FUNCTIONS`, `FTS5`, `RTREE`, `GEOPOLY`, `DBSTAT_VTAB`, `STMTVTAB`, `BYTECODE_VTAB`, `COLUMN_METADATA`, `PERCENTILE` | The features that a tutorial can show. |

`wasm-opt -O2` runs on the output. The module is about 1.3 MB.

## The imports

The module imports three functions from `env` and nothing else.

| Import | Type | wazero | Browser |
| --- | --- | --- | --- |
| `xo_now` | `() -> f64` | milliseconds since the Unix epoch | `Date.now` |
| `xo_random` | `() -> f64` | a number from `crypto/rand` in [0, 1) | `Math.random` |
| `xo_interrupted` | `(i32) -> i32` | whether the statement of a connection is canceled | `Function.prototype`, which is always 0 |

The randomness in a browser comes from `Math.random`, which is not a
cryptographic source. Do not use `randomblob` there for a secret.

## The exports

The Go side calls each export by the name in `fnNames` in `module.go`. Every
one takes and returns 32 bit integers (D2).

From SQLite: `malloc`, `free`, `strlen`, `sqlite3_free`, `sqlite3_libversion`,
`sqlite3_open_v2`, `sqlite3_close_v2`, `sqlite3_errmsg`,
`sqlite3_extended_errcode`, `sqlite3_errstr`, `sqlite3_prepare_v3`,
`sqlite3_finalize`, `sqlite3_reset`, `sqlite3_clear_bindings`,
`sqlite3_bind_parameter_count`, `sqlite3_column_count`,
`sqlite3_get_autocommit` and `sqlite3_stmt_readonly`.

From `xo.c`:

| Export | What it does |
| --- | --- |
| `xo_step(stmt, out)` | Steps a statement. On a row it encodes every value in one buffer and writes its address and length to `out`. |
| `xo_columns(stmt, out)` | Encodes the name and the declared type of every column. |
| `xo_bind(stmt, buf, len)` | Binds every argument of a statement from one buffer. |
| `xo_result(db, out)` | Writes the last row id and the count of changed rows as two 64 bit integers. |
| `xo_watch(db, w)` | Sets the progress handler that stops a statement at its deadline or when it is canceled. |
| `xo_deserialize(db, schema, buf, len)` | Replaces a database with a copy of the bytes of a file. |
| `xo_load(db, schema, buf, len)` | Copies the bytes of a file into a database that other connections share, for `Preload` (D9). |
| `xo_serialize(db, schema, out)` | Returns the bytes of a database. |

A value in a buffer is one type byte, from 1 for an integer to 5 for NULL, as
SQLite numbers them. An integer or a float follows in eight bytes. Text or a
blob follows as a length in four bytes and the bytes. Every number is little
endian. `encodeArgs` and `decodeRow` in `types.go` are the Go side.

## Cancellation

SQLite asks the progress handler every 4096 instructions. The handler stops
the statement if its deadline passed, or if `xo_interrupted` says that the
statement is canceled. The deadline is in the memory of the module, and the
module reads the clock itself, so a deadline works in a browser too.

A browser runs one thing at a time, and nothing can set the flag of a
cancellation while SQLite runs. A context with a deadline stops a statement
there. A context that is only canceled stops it at the next row.
