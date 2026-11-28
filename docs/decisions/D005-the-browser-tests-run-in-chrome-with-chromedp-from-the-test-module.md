# D5. The browser tests run in Chrome with chromedp from the test module

Status: Decided.

`go test ./...` in the root runs every test on wazero. The `test` module, which
has its own `go.mod`, holds `TestBrowser`. It builds the tests of the root
package with `GOOS=js GOARCH=wasm go test -c`, serves them with
`testdata/index.html` and the `wasm_exec.js` of the toolchain, and runs them in
headless Chrome with chromedp. It runs the tests of `driver_test.go`, so a
statement is tested the same way on both machines of D2.

`TestBrowser` is skipped when no Chrome is found. `SQLITE3WASM_CHROME` names one.

## Reason

The maintainers asked for chromedp in a `test` package, and for the root to
keep its dependencies to a minimum. A module of its own keeps chromedp out of
every program that imports the driver.

The tests of `driver_test.go` are the tests. Running the same binary in Chrome
means that no second copy of them can drift.

## Rejected

- `agnivade/wasmbrowsertest`, which runs a Go test binary in Chrome. It works
  too, and the page here is twenty lines. A harness that the repository owns
  can also run the TinyGo build of D6, which needs a different `wasm_exec.js`.
- Node.js with `go_js_wasm_exec`. It is not a browser, and the browser is what
  the package is for.
