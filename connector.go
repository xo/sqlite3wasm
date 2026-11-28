package sqlite3wasm

import (
	"context"
	"database/sql/driver"
	"fmt"
	"io"
	"sync"
)

// Connector opens connections. It owns one instance of SQLite, which it makes
// at the first connection and which every connection it opens shares. Close
// it after every connection is closed, and database/sql does that when the DB
// is closed (D4).
type Connector struct {
	cfg Config

	mu  sync.Mutex
	mod *module
	// hold is a connection that the connector keeps open to a memdb
	// database, because SQLite frees one when its last connection closes,
	// and database/sql closes idle connections.
	hold *Conn
}

var (
	_ driver.Connector = (*Connector)(nil)
	_ io.Closer        = (*Connector)(nil)
)

// NewConnector returns a connector for cfg. It does not instantiate SQLite
// until the first connection.
func NewConnector(cfg Config) *Connector {
	return &Connector{cfg: cfg}
}

// Driver returns the driver.
func (*Connector) Driver() driver.Driver { return &Driver{} }

// Connect opens a connection and runs the pragmas of the configuration on it.
// For a memdb database, the first call also opens the connection that keeps
// the database alive until Close, and loads into it the data that Preload
// registered for the name, if there is any (D4, D9).
func (c *Connector) Connect(ctx context.Context) (driver.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	mod, err := c.module(ctx)
	if err != nil {
		return nil, err
	}
	if c.hold == nil && !c.cfg.memory() {
		hold, err := open(ctx, mod, c.cfg.filename(), false)
		if err != nil {
			return nil, err
		}
		if data := preloaded(c.cfg.Name); data != nil {
			if err := hold.load(ctx, data); err != nil {
				_ = hold.Close()
				return nil, fmt.Errorf("loading the preloaded %s: %w", c.cfg.Name, err)
			}
		}
		c.hold = hold
	}
	conn, err := open(ctx, mod, c.cfg.filename(), c.cfg.memory())
	if err != nil {
		return nil, err
	}
	for _, p := range c.cfg.Pragmas {
		if _, err := conn.ExecContext(ctx, "PRAGMA "+p, nil); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

// module returns the instance of SQLite, and makes it at the first call.
// c.mu must be held.
func (c *Connector) module(ctx context.Context) (*module, error) {
	if c.mod == nil {
		mod, err := newModule(ctx)
		if err != nil {
			return nil, err
		}
		c.mod = mod
	}
	return c.mod, nil
}

// Close frees the instance of SQLite and every database in it. A connection
// that is still open fails from then on.
func (c *Connector) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hold != nil {
		_ = c.hold.Close()
		c.hold = nil
	}
	if c.mod == nil {
		return nil
	}
	// database/sql gives Close no context, and freeing the module does not
	// wait on anything a context can cancel.
	err := c.mod.close(context.Background())
	c.mod = nil
	return err
}
