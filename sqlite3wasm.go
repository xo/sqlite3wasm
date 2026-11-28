// Package sqlite3wasm is a database/sql driver for SQLite that needs no cgo.
//
// SQLite is built for WebAssembly with zig and embedded in the package. In a
// Go program built for a browser, with GOOS=js GOARCH=wasm, the WebAssembly
// engine of the browser runs that module next to the Go program, at full
// speed. On every other target, wazero runs it inside the Go program. That
// build exists so that go test ./... runs anywhere, and it is not meant for
// production (D1, D2).
//
// Import it for its side effect and open a database by name:
//
//	import _ "github.com/xo/sqlite3wasm"
//
//	db, err := sql.Open("sqlite3wasm", ":memory:")
//
// Every database is in memory. ":memory:" is a database of one connection.
// Any other name is a memdb database, which every connection of the same
// sql.DB shares. [ParseDSN] describes the data source name, and
// [Conn.Deserialize] loads a database from its bytes (D4).
package sqlite3wasm

import (
	"context"
	"database/sql"
	"database/sql/driver"
)

// Name is the name the driver registers under.
const Name = "sqlite3wasm"

func init() {
	sql.Register(Name, &Driver{})
}

// Driver is the database/sql driver.
type Driver struct{}

var (
	_ driver.Driver        = (*Driver)(nil)
	_ driver.DriverContext = (*Driver)(nil)
)

// Open opens a connection with a connector of its own. database/sql calls
// [Driver.OpenConnector] instead, so that the connections of one sql.DB share
// one module.
func (d *Driver) Open(dsn string) (driver.Conn, error) {
	c, err := d.OpenConnector(dsn)
	if err != nil {
		return nil, err
	}
	return c.Connect(context.Background())
}

// OpenConnector parses the data source name and returns a connector.
func (*Driver) OpenConnector(dsn string) (driver.Connector, error) {
	cfg, err := ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	return NewConnector(cfg), nil
}
