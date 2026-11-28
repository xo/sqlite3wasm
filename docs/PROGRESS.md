# Progress

Where the work stands, so that a session that ended can resume.

## Done

- `wasm/sqlite3.wasm` builds with zig 0.17.1 from SQLite 3.54.1. It imports
  three functions and nothing from WASI (D3).
- The driver runs on wazero and in Chrome. The tests of `driver_test.go` pass
  on both: types, several statements in one call, error codes, a deadline that
  stops a statement, a memdb database shared by two connections,
  `Serialize` and `Deserialize`, read only transactions and `AutoCommit`.
- `Preload` gives a memdb database its starting content, as the `usql`
  session proposed and the maintainers chose (D9). The page that starts
  `usql` calls it, and `usql` changes nothing.
- `cmd/demo` in the `test` module runs in Chrome when built by Go and by
  TinyGo (D6).
- The repository follows the layout of the other `xo` repositories (D8).

## Not done

The first commit is on `main` on GitHub. The CI workflow had not run on a
GitHub runner before it, so read its first runs closely. `docs/BACKLOG.md`
holds the rest.

## Peers

The `usql` session described what a bare import driver needs: one name
registered from `init`, an error with the codes, `AutoCommit`, declared types
and cancellation. `dburl` v0.59.0 has the `sqlite3wasm` scheme, only when built
with `-tags sqlite3wasm`. It uses the generator `GenOpaque` with no `_loc`
key, the dialect `sqlite3` and the driver `sqlite3wasm`. In that build it
takes every name and alias of the `sqlite3` and `moderncsqlite` schemes, the
`file:` scheme and the extensions `.db`, `.sqlite` and `.sqlite3`. dburl D76
records it. The `dbimp` session
described its driver conventions, which D7 and the backlog follow up.
