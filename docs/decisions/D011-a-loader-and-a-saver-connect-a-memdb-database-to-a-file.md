# D11. A loader and a saver connect a memdb database to a file

Status: Decided. Amends D9.

`sqlite3wasm.SetLoader(load)` makes `load` the source of a memdb database that
no `Preload` names. `load` has the type
`func(ctx context.Context, name string) ([]byte, error)`. The first connection
of each connector calls it once and loads what it returns. A nil result, or
an error that matches `fs.ErrNotExist`, starts an empty database. Any other
error fails the open.

`sqlite3wasm.SetSaver(save)` makes `save` the place where such a database is
written. `save` has the type
`func(ctx context.Context, name string, data []byte) error`. The connector
calls it in `Close`, which `database/sql` calls when the `DB` closes. It calls
it only for a database that the loader gave, and only when the SHA-256 of the
content differs from the one after the load. An error of the saver is the
error of `Close`. A database that `Preload` names is never saved, so D9 stays
as it was.

The program that starts a client sets both from `main`, and never from
`init`. Each is one for the whole process. `name` is the name as `Config`
holds it, with a slash in front. A relative name is not resolved against a
directory, so the client passes an absolute name, such as
`/home/user/examples.db`. In `usql`, `dburl` makes the name absolute.

## Reason

In the `usql` demo, `ls` shows `/home/user/examples.db`, and `usql
sq:/home/user/examples.db` opened an empty database. A table that `usql`
created never reached a file. The demo worked only because `main.go`
preloaded the two databases by their exact names. A loader and a saver make
the file system of the program the store of the database, and the client
needs no change.

The maintainers chose a loader for the whole process and absolute names over
a loader for each connector. Two `usql` commands of one page can run at once
from different directories, so a relative name has no single meaning. An
absolute name has one. `usql` opens a database through `sql.Open` and never
sees a connector, so a loader for each connector needs a way through
`database/sql` that does not exist.

The connector already keeps one connection to the database until `Close`
(D9), so `Close` is the moment when the last connection closes.

## What it amends

D9 rejected a loader that the connector calls at its first connection. This
is that loader, with a saver beside it. `Preload` still comes first.

## Rejected

- A loader for each connector, for the reasons above.
- A save after each transaction. A file system in a browser is in memory too,
  and a save on `Close` copies the database once.
- A save without the check of the SHA-256. Then a read creates a file, which
  a native SQLite does not do.
