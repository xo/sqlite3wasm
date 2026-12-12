# Decisions

Every decision this project made is a file in this folder, one per decision,
named by its number and its title. This table is the index. Find the number
here, then open the file.

Each file opens with its status. "Decided" means a maintainer chose it.
"Proposed" means an agent or a peer session suggested it and no maintainer
has confirmed it. A decision that changes an earlier one says so in its
status. It writes "Amends" and the number. The earlier one says it back, with
"Amended by" and the number. Read the status before the decision.

A new decision gets the next number and a file of its own. Add its row here.
`TestTheDecisionIndexIsComplete` fails when a decision has no row or a row is
wrong, and it prints the row to add.

| # | Decision | Status |
| --- | --- | --- |
| [D1](D001-the-browser-runs-sqlite-in-its-own-engine-and-wazero-is-for-tests.md) | The browser runs SQLite in its own engine and wazero is for tests | Decided |
| [D2](D002-one-driver-over-two-machines-chosen-by-the-js-build-tag.md) | One driver over two machines chosen by the js build tag | Proposed |
| [D3](D003-sqlite-is-built-with-zig-with-no-file-layer-and-no-wasi-import.md) | SQLite is built with zig with no file layer and no WASI import | Proposed. Amended by D10 |
| [D4](D004-each-connector-owns-one-module-and-every-database-is-in-memory.md) | Each connector owns one module and every database is in memory | Proposed. Amended by D9 |
| [D5](D005-the-browser-tests-run-in-chrome-with-chromedp-from-the-test-module.md) | The browser tests run in Chrome with chromedp from the test module | Decided |
| [D6](D006-tinygo-is-tested-and-not-required.md) | TinyGo is tested and not required | Proposed |
| [D7](D007-the-root-module-depends-on-wazero-and-nothing-else.md) | The root module depends on wazero and nothing else | Proposed |
| [D8](D008-agents-md-holds-the-rules-and-the-skills-are-copies.md) | AGENTS.md holds the rules and the skills are copies | Decided |
| [D9](D009-preload-gives-a-memdb-database-its-starting-content.md) | Preload gives a memdb database its starting content | Decided. Amends D4. Amended by D11 |
| [D10](D010-a-browser-build-fetches-the-module-and-checks-its-sha-256.md) | A browser build fetches the module and checks its SHA-256 | Decided. Amends D3 |
| [D11](D011-a-loader-and-a-saver-connect-a-memdb-database-to-a-file.md) | A loader and a saver connect a memdb database to a file | Decided. Amends D9 |
