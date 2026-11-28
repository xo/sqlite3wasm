# Backlog

Work that is known and not done, and the questions that are open. Do not
decide an open question on your own. Ask the maintainers.

## Open questions

- Whether the driver imports `github.com/xo/dbimp` for its option type, its
  value kinds and its contract tests, as the other `xo` drivers do (D7).
  `dbimptest.RunContract` assumes a server. The driver needs a new contract
  mode in `dbimp` or an exception from its gates.
- Whether `usql` links the wazero build at all, or only the browser build
  under a build constraint. That is a decision for `usql`.
- Whether the browser runs SQLite in a Worker. A long statement blocks the
  page while it runs, and only a Worker avoids that. A Worker also allows OPFS.

## Work

- Fill `SQLITE_SHA3` in `wasm/build.sh` and build the module again from the
  download, so that the committed module comes from the script alone.
- Named arguments. `sqlite3_bind_parameter_index` is not exported yet, and
  `CheckNamedValue` refuses a name.
- `driver.SessionResetter`, if a connection gains state that a pool needs to
  reset.
- OPFS persistence, which works only in a Worker (D3).
- A CI job that runs the browser tests. The workflow runs them on
  `ubuntu-latest`, which has Chrome, and has not run on GitHub yet.
- A loader function that the connector calls at its first connection, if a
  tutorial needs to fetch a database only when it is opened. D9 rejected it
  for now.
- A benchmark of the browser machine against the wazero machine and against
  the JavaScript build from sqlite.org, to measure what D1 claims.
