# D9. Preload gives a memdb database its starting content

Status: Decided. Amends D4. Amended by D11.

`sqlite3wasm.Preload(name string, data []byte) error` registers the bytes of a
database file under a memdb name. The first connection of each connector that
opens that name loads a copy, and every connection of the connector shares it.
Writes change only that copy, so each new `sql.DB` starts from the data again.
`Preload(name, nil)` removes the entry. An empty name and `:memory:` are an
error, because no other connection can share such a database.

The program that starts a client calls `Preload`, and never `init`. For the
tutorial, the page fetches `northwind.db`, calls
`sqlite3wasm.Preload("northwind.db", data)` and starts `usql`. `usql` opens
`sqlite3wasm:northwind.db` as it opens any other database, so the commands and
the recordings of the tutorial match the ones that `usql` runs natively.

The connector also keeps one connection of its own open to a memdb database
until `Close`. SQLite frees a memdb database when its last connection closes,
and `database/sql` closes idle connections, so without it the database can
lose its content between two statements.

## Reason

The maintainers chose the design that the `usql` session proposed. `usql`
opens a connection by URL through `dburl` and calls `sql.Open`, which reaches
the one `Driver` that `init` registers. The page never sees the connector that
`usql` makes, so the content has to be reachable from the package. `Preload`
keeps `usql` unaware of images, and needs no change in `usql` or in `dburl`.

`xo.c` loads the data with `xo_load`, which deserializes it into a private
database and copies that into the memdb database with the backup interface.
`sqlite3_deserialize` gives the connection a private copy, so it cannot fill a
database that other connections share.

## What it amends

D4 keeps every state in the connector. The table of `Preload` is the one
exception: state in the package that a caller sets. The host program sets it,
not a library, so the rule against global state in `init` that `usql` keeps
does not apply.

## Rejected

- A loader function that the connector calls at its first connection, so that
  a page fetches a database only when the client opens it. The maintainers
  chose the simpler `Preload` for now.
- A key in the data source name that names a URL. The driver then fetches,
  and URLs reach the connection strings and the history of `usql`.
