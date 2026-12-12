# D3. SQLite is built with zig with no file layer and no WASI import

Status: Proposed. Amended by D10.

`wasm/build.sh` builds `wasm/sqlite3.wasm` from the SQLite amalgamation and
`wasm/xo.c` with `zig cc -target wasm32-wasi`, and runs `wasm-opt` on the
result. The module is committed, and `go:embed` puts it in the package, so a
user of the package needs neither zig nor a build step.

SQLite is built with `SQLITE_OS_OTHER=1`. `xo.c` registers the one operating
system layer, which opens no file. Every database is in memory, and
`SQLITE_TEMP_STORE=3` keeps every temporary file in memory too. The module
imports three functions from `env`: `xo_now`, `xo_random` and
`xo_interrupted`. It imports nothing from WASI. In a browser the three are
`Date.now`, `Math.random` and `Function.prototype`, so no Go code runs while
SQLite runs, and the page needs no WASI shim.

`docs/WASM.md` lists every flag and every export.

## Reason

The standard library of WASI gives SQLite its string and memory functions, and
zig ships it for that target. With no file layer, nothing in SQLite calls
WASI, so the linker keeps no WASI import. A browser has no file system to give
SQLite in any case.

`xo.c` moves a whole row, or every argument of a statement, in one buffer. A
call from Go to the module in a browser goes through JavaScript and costs far
more than a call inside wazero. One call and one copy for each row is what
keeps the browser fast.

## Rejected

- `wasm32-freestanding`. It has no C library, and the driver must supply
  one.
- wasi-sdk, which `ncruces/go-sqlite3` used. zig is one download with no other
  tool, and it is what the maintainers asked for.
- A file layer over OPFS. It works only in a Worker, and two tabs must not
  write one file. It stays in `docs/BACKLOG.md`.
