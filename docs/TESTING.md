# Testing

The tests run in two places. Both run the same tests of `driver_test.go`.

## On wazero

```bash
go test -race -count=2 ./...
```

This runs every test of the root module on wazero. It needs Go and nothing
else. The first connection of a run compiles the module, which takes a few
seconds under `-race`.

## In a browser

```bash
cd test && go test -count=1 ./...
```

`TestBrowser` builds the tests of the root package for `GOOS=js GOARCH=wasm`
and runs them in headless Chrome with chromedp. `TestDemo` builds `cmd/demo`
with Go and with TinyGo, runs each in Chrome and compares the output (D5, D6).

The tests look for Chrome on the `PATH` under its usual names. If
`SQLITE3WASM_CHROME` names a Chrome, they use that one. With no Chrome they
skip. `TestDemo` skips TinyGo when `tinygo` is not on the `PATH`.

The harness is `test/testdata/index.html`. It loads `wasm_exec.js` from the
toolchain that built the program, runs the program and keeps what it prints.
`window.done`, `window.exitCode` and `window.output` are what chromedp reads.
The tests copy `wasm/sqlite3.wasm` beside the page, because a browser build
fetches it (D10). `TestDemoWithoutTheModule` runs the demo without it and
expects an error that names the URL.

To watch a run by hand, build a program, copy the files into a directory and
serve it:

```bash
GOOS=js GOARCH=wasm go build -o /tmp/demo/demo.wasm ./test/cmd/demo
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" test/testdata/index.html wasm/sqlite3.wasm /tmp/demo/
```

Then open `index.html?wasm=demo.wasm` from any static file server and read the
console.

## What the browser cannot test

A test that needs the file system of the repository, such as the tests in
`docs_test.go`, cannot run in a browser. `TestBrowser` runs only the tests of
`driver_test.go`.
