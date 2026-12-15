<div align="center">
  <a href="#about" title="About">About</a> |
  <a href="#installing" title="Installing">Installing</a> |
  <a href="#features" title="Features">Features</a> |
  <a href="#using" title="Using">Using</a> |
  <a href="#dsn" title="DSN">DSN</a> |
  <a href="#how-it-works" title="How it works">How it works</a> |
  <a href="#testing" title="Testing">Testing</a> |
  <a href="#documents" title="Documents">Documents</a> |
  <a href="#related-projects" title="Related projects">Related projects</a> |
  <a href="#contributing" title="Contributing">Contributing</a>
</div>

<br/>

[![Unit Tests][sqlite3wasm-ci-status]][sqlite3wasm-ci]
[![Go Reference][goref-sqlite3wasm-status]][goref-sqlite3wasm]
[![Releases][release-status]][releases]
[![Discord Discussion][discord-status]][discord]

[sqlite3wasm-ci]: https://github.com/xo/sqlite3wasm/actions/workflows/test.yml "Test CI"
[sqlite3wasm-ci-status]: https://github.com/xo/sqlite3wasm/actions/workflows/test.yml/badge.svg "Test CI"
[goref-sqlite3wasm]: https://pkg.go.dev/github.com/xo/sqlite3wasm "Go Reference"
[goref-sqlite3wasm-status]: https://pkg.go.dev/badge/github.com/xo/sqlite3wasm.svg "Go Reference"
[release-status]: https://img.shields.io/github/v/release/xo/sqlite3wasm?display_name=tag "Latest Release"
[releases]: https://github.com/xo/sqlite3wasm/releases "Releases"
[discord]: https://discord.gg/WDWAgXwJqN "Discord Discussion"
[discord-status]: https://img.shields.io/discord/829150509658013727.svg?label=Discord&logo=Discord&colorB=7289da&style=flat-square "Discord Discussion"

# About

`sqlite3wasm` is a `database/sql` driver for [SQLite][sqlite] that needs no
cgo. SQLite is built for WebAssembly with [zig][zig]. A browser build fetches
the module at the first open, and every other build embeds it.

It is made for Go programs that run in a web browser. In a program built with
`GOOS=js GOARCH=wasm`, the WebAssembly engine of the browser runs SQLite next
to the Go program, at the speed it has anywhere else in that browser. No
WebAssembly runs inside other WebAssembly. The first user is an interactive
tutorial for [`usql`][usql] on [`usql-site`][usql-site].

On every other target, [wazero][wazero] runs the same module inside the Go
program. That build exists so that `go test ./...` runs on any computer, and
it is not meant for production. For SQLite in a Go program outside a browser,
use [`mattn/go-sqlite3`][mattn] or [`modernc.org/sqlite`][modernc].

The package also builds with [TinyGo][tinygo], and a TinyGo program is about a
third of the size of the same Go program.

# Features

The driver has these features:

- Transactions. SQLite has one isolation level, serializable. A read-only
  transaction refuses a statement that writes.
- Pragmas. The DSN key `pragma` runs a pragma on each new connection.
- Preload. `Preload` gives a named database its starting content.
- A loader and a saver. `SetLoader` and `SetSaver` read a named database from
  a store, and write it back when it changed.
- Serialize. `Conn.Serialize` and `Conn.Deserialize` move a whole database as
  bytes.
- Cancellation. A context that ends stops a long statement, in a browser too.
- The browser build. A program built with `GOOS=js GOARCH=wasm` fetches the
  module and runs it in the WebAssembly engine of the browser.
- TinyGo. The package builds with TinyGo.

# Installing

```sh
go get github.com/xo/sqlite3wasm
```

The only dependency is wazero, and a browser build does not link it. You need
neither zig nor a C compiler. The built module is in the repository.

A program built for a browser fetches the module from the URL `sqlite3.wasm`,
relative to the page, at the first open. Copy the module of the version that
`go.mod` requires beside the page:

```sh
cp "$(go list -m -f '{{.Dir}}' github.com/xo/sqlite3wasm)/wasm/sqlite3.wasm" site/
```

To fetch it from another URL, call `sqlite3wasm.SetModuleURL(url)` from `main`
before the first open. The driver checks the SHA-256 of the module before it
runs it, so a module of another version fails the open with
`ErrChecksum`. A fetch that fails returns `ErrFetch` and the URL.

# Using

```go
import (
	"database/sql"

	_ "github.com/xo/sqlite3wasm"
)

db, err := sql.Open("sqlite3wasm", ":memory:")
```

Every database is in memory. `:memory:` opens a database for one connection.
Any other name, such as `northwind.db`, opens a database that every connection
of the same `sql.DB` shares. The [DSN](#dsn) section has the keys.

To give a named database its starting content, such as a file that a page
fetched, call `Preload` before the database is opened. The first connection
of each `sql.DB` loads a copy, so a client such as `usql` opens the name as it
opens any other database:

```go
err := sqlite3wasm.Preload("northwind.db", data)
db, err := sql.Open("sqlite3wasm", "northwind.db")
```

To make a file system the store of named databases, call `SetLoader` and
`SetSaver` from `main`. The first connection of each `sql.DB` calls the
loader for a name that no `Preload` names. When the `sql.DB` closes, the
saver gets the bytes of the database if they changed. Each is one for the
whole process, so the client passes an absolute name, such as
`/home/user/examples.db`:

```go
sqlite3wasm.SetLoader(func(ctx context.Context, name string) ([]byte, error) {
	return os.ReadFile(name)
})
sqlite3wasm.SetSaver(func(ctx context.Context, name string, data []byte) error {
	return os.WriteFile(name, data, 0o644)
})
```

To load a database file into one connection, pass its bytes to
`Conn.Deserialize` through `sql.Conn.Raw`:

```go
conn, err := db.Conn(ctx)
err = conn.Raw(func(dc any) error {
	return dc.(*sqlite3wasm.Conn).Deserialize(ctx, "main", data)
})
```

`Conn.Serialize` returns the bytes of a database. `Conn.AutoCommit` says
whether the connection is outside a transaction.

Placeholders are `?`. An error from SQLite is a `*sqlite3wasm.Error` with the
primary and the extended result code, and `errors.Is(err,
sqlite3wasm.ErrConstraint)` tests the primary code.
[`docs/INTERFACES.md`](docs/INTERFACES.md) has the mapping of types.

A context with a deadline stops a long statement, in a browser too. Do not
open the first connection from a function that JavaScript calls, such as an
event handler, because it waits for the browser to fetch and compile the
module.

# DSN

A DSN (data source name) has this form:

```text
[sqlite3wasm:]name[?key=value&...]
```

The scheme `sqlite3wasm:` is optional. The name is `:memory:` or the name of a
shared database, such as `northwind.db`. An empty name is the same as
`:memory:`. The query has these keys:

| Key | Value | Default |
| --- | --- | --- |
| `pragma` | A pragma that runs on each new connection, as `PRAGMA` followed by the value, such as `foreign_keys(0)`. The key can repeat, and the pragmas run in order. | none |

Any other key is an error, `ErrUnknownKey`, so that a spelling mistake does not
go unseen. For example:

```text
sqlite3wasm:northwind.db?pragma=foreign_keys(0)&pragma=cache_size(-4000)
```

`ParseDSN` returns a `Config`, and `FormatDSN` writes one back.

# How it works

`wasm/sqlite3.wasm` is SQLite with a small C layer, `wasm/xo.c`. It has no
file layer and imports no WASI function, only three functions that are built
into JavaScript. So a browser needs no shim and no script of ours to run it.

The driver reaches the module through one of two files, chosen by the `js`
build tag. `machine_wazero.go` calls it with wazero. `machine_js.go` fetches
the module, checks it and compiles it with `WebAssembly.compile`, and calls it
with `syscall/js`.
The rest of the driver is the same for both. One call and one copy move a
whole row. [`docs/WASM.md`](docs/WASM.md) has the build, the flags, the imports
and the exports.

# Testing

```bash
go test ./...
cd test && go test ./...
```

The first command runs the tests on wazero. The second runs the same tests in
headless Chrome with [chromedp][chromedp], and runs a small program built by Go
and by TinyGo in Chrome. [`docs/TESTING.md`](docs/TESTING.md) has the details.

# Documents

| To do this | Read |
| --- | --- |
| Build the module, or change a flag, an import or an export | [`docs/WASM.md`](docs/WASM.md) |
| Run the tests, on wazero or in a browser | [`docs/TESTING.md`](docs/TESTING.md) |
| See which interfaces the driver implements and how it maps types | [`docs/INTERFACES.md`](docs/INTERFACES.md) |
| Find out why something is the way it is | [`docs/decisions/README.md`](docs/decisions/README.md) |
| Find work that is known and not done | [`docs/BACKLOG.md`](docs/BACKLOG.md) |
| See where the work stands | [`docs/PROGRESS.md`](docs/PROGRESS.md) |

There are 11 decisions so far.

# Related projects

- [`usql`][usql] is a universal command line client for SQL databases. It is
  the program that the browser tutorial runs.
- [`usql-site`][usql-site] is the website of `usql`, which will hold the
  tutorial.
- [`dburl`][dburl] parses database URLs for `usql` and names this driver for
  the scheme `sqlite3wasm`.
- [`dbmeta`][dbmeta] reads the metadata of a database for `usql`, and reads
  SQLite for this driver.
- [`dbimp`][dbimp] holds the `xo` drivers for databases with an HTTP interface,
  whose layout this driver follows. [`odbc`][odbc], [`cassandra`][cassandra]
  and [`oracle`][oracle] are the other `xo` drivers.
- [wazero][wazero] runs WebAssembly in Go with no cgo.
- [zig][zig] builds the module.
- [chromedp][chromedp] drives Chrome for the browser tests.
- [TinyGo][tinygo] builds small Go programs for WebAssembly.
- [`ncruces/go-sqlite3`][ncruces] runs SQLite on wazero, and is where to look
  for a full featured driver of that kind.

# Contributing

Read [`CONTRIBUTING.md`](CONTRIBUTING.md) and [`AGENTS.md`](AGENTS.md). Ask
questions on [Discord][discord].

[sqlite]: https://sqlite.org
[zig]: https://ziglang.org
[wazero]: https://wazero.io
[tinygo]: https://tinygo.org
[chromedp]: https://github.com/chromedp/chromedp
[usql]: https://github.com/xo/usql
[usql-site]: https://github.com/xo/usql-site
[dburl]: https://github.com/xo/dburl
[dbmeta]: https://github.com/xo/dbmeta
[dbimp]: https://github.com/xo/dbimp
[odbc]: https://github.com/xo/odbc
[cassandra]: https://github.com/xo/cassandra
[oracle]: https://github.com/xo/oracle
[mattn]: https://github.com/mattn/go-sqlite3
[modernc]: https://gitlab.com/cznic/sqlite
[ncruces]: https://github.com/ncruces/go-sqlite3
