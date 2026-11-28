# D6. TinyGo is tested and not required

Status: Proposed.

The package builds with TinyGo for `-target wasm` with no change. The browser
machine of D2 uses `syscall/js` and `go:embed`, which TinyGo has.
`TestDemo` in the `test` module builds `cmd/demo` with Go and with TinyGo and
runs each in Chrome. It skips TinyGo when it is not installed.

The TinyGo build of the demo was 1.8 MB, and the Go build was 5.2 MB. The
module is 1.3 MB of each.

## Reason

The maintainers asked for TinyGo if it works and said that it is not
necessary. It works, and a smaller download matters for a page.

A TinyGo program in a browser does not end while a goroutine of `database/sql`
waits, so `cmd/demo` calls `os.Exit` when it is done.

## Rejected

- Linking `sqlite3.c` into the TinyGo program with cgo, which TinyGo supports.
  It gives one memory and no copies. But the C code then builds differently
  for each toolchain, and the Go build cannot share it.
