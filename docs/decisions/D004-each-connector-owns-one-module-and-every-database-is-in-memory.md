# D4. Each connector owns one module and every database is in memory

Status: Proposed. Amended by D9.

A `Connector`, which `sql.Open` makes once for each `sql.DB`, instantiates the
module at its first connection and frees it in `Close`. Every connection of
that connector shares the module, and a lock serializes every call into it.

The name `:memory:`, or an empty name, opens a database that belongs to one
connection, as in any SQLite driver. Any other name opens a memdb database,
which every connection of the same connector shares. `Conn.Deserialize` loads
a database from the bytes of a file, such as one that a page fetched, and
`Conn.Serialize` returns them.

## Reason

`database/sql` keeps a pool of connections. A memdb database lets the pool
share one database, and that needs every connection in one module. SQLite is
built with `SQLITE_THREADSAFE=0`, so one lock for each module is the whole
locking design.

The module is compiled once for each process, so a second connector pays only
for an instance.

## Rejected

- One module for each connection. Then no connection can share a memdb
  database.
- One module for the process. Then two `sql.DB` values share every named
  database, and the package holds state that its caller does not own.
