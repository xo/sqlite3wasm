# Interfaces

This is every interface of `database/sql/driver` that the driver implements.
The assertions at the top of each file hold the list.

| Type | Interfaces |
| --- | --- |
| `Driver` | `driver.Driver`, `driver.DriverContext` |
| `Connector` | `driver.Connector`, `io.Closer` |
| `Conn` | `driver.Conn`, `driver.ConnBeginTx`, `driver.ConnPrepareContext`, `driver.ExecerContext`, `driver.QueryerContext`, `driver.Pinger`, `driver.Validator`, `driver.NamedValueChecker` |
| `Stmt` | `driver.Stmt`, `driver.StmtExecContext`, `driver.StmtQueryContext` |
| `Rows` | `driver.Rows`, `driver.RowsColumnTypeDatabaseTypeName`, `driver.RowsColumnTypeScanType`, `driver.RowsColumnTypeNullable` |

`Preload` gives a memdb database its starting content before a client opens
it (D9). `SetLoader` and `SetSaver` connect a memdb database to a file (D11).
`SetModuleURL` sets the URL that a browser build fetches the module from
(D10).

`Conn` also has methods that a caller reaches through `sql.Conn.Raw`:
`AutoCommit`, which `usql` reads for its prompt, `Version`, `Deserialize` and
`Serialize`.

`*Error` has `AuthenticationRefused` and `ErrVerbose`, which `usql` asks every
error for.

## Values

| SQLite | Go |
| --- | --- |
| INTEGER | `int64`, or `bool` when the declared type is BOOLEAN or BOOL |
| REAL | `float64` |
| TEXT | `string`, or `time.Time` when the declared type is DATE, DATETIME or TIMESTAMP and the text parses |
| BLOB | `[]byte` |
| NULL | `nil`, and never a zero value |

An argument can be `nil`, `int64`, `float64`, `bool`, `string`, `[]byte` or
`time.Time`, and `database/sql` converts the other numeric types to these. A
`bool` binds as 0 or 1, a `time.Time` as text in `TimeFormat`, and a nil
`[]byte` as NULL. This is what `mattn/go-sqlite3` does, so a database file reads
the same with either driver.
