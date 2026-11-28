# D1. The browser runs SQLite in its own engine and wazero is for tests

Status: Decided.

The package exists for a browser. The goal is an interactive `usql` tutorial
on `usql-site`, which a person opens in a web browser and uses there.

In a Go program built with `GOOS=js GOARCH=wasm`, the WebAssembly engine of the
browser runs SQLite as a module of its own, next to the Go program. On every
other target, wazero runs the same module inside the Go program. That build is
for `go test ./...` and is not meant for production.

## Reason

A Go program in a browser is already WebAssembly. If it runs SQLite with
wazero, one WebAssembly program interprets another, and every statement pays
for it. The engine of the browser compiles the module itself, so
SQLite runs at the speed it has anywhere else in that browser.

wazero lets the tests run on any computer with no browser and no cgo.

## Rejected

- wazero in the browser. It is the cost that this decision avoids.
- A JavaScript build of SQLite, such as the one from sqlite.org, with Go
  calling it. It brings a JavaScript layer that the Go side does not control,
  and it needs a page that loads it before the Go program starts.
- `modernc.org/sqlite`, which is SQLite translated to Go. In a browser it is Go
  code compiled to WebAssembly, which is slower than C compiled to WebAssembly.
