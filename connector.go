package sqlite3wasm

import (
	"context"
	"crypto/sha256"
	"database/sql/driver"
	"errors"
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
	// loaded reports whether the Loader gave the database, and sum is the
	// SHA-256 of its content then. Close saves it when the content changed.
	loaded bool
	sum    [sha256.Size]byte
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
// registered for the name, or else what the Loader gives (D4, D9, D11).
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
		if err := c.fill(ctx, hold); err != nil {
			_ = hold.Close()
			return nil, err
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

// fill gives a new memdb database its starting content: the data of
// Preload, or else what the Loader gives. c.mu must be held.
func (c *Connector) fill(ctx context.Context, hold *Conn) error {
	if data := preloaded(c.cfg.Name); data != nil {
		if err := hold.load(ctx, data); err != nil {
			return fmt.Errorf("loading the preloaded %s: %w", c.cfg.Name, err)
		}
		return nil
	}
	load := loader()
	if load == nil {
		return nil
	}
	data, err := loadFile(ctx, load, c.cfg.Name)
	if err != nil {
		return err
	}
	if data != nil {
		if err := hold.load(ctx, data); err != nil {
			return fmt.Errorf("loading %s: %w", c.cfg.Name, err)
		}
	}
	if c.sum, _, err = hold.digest(ctx); err != nil {
		return fmt.Errorf("reading %s: %w", c.cfg.Name, err)
	}
	c.loaded = true
	return nil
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

// Close saves a database that the Loader gave, if its content changed and a
// Saver is set. Then it frees the instance of SQLite and every database in
// it. A connection that is still open fails from then on.
func (c *Connector) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	// database/sql gives Close no context. Freeing the module waits on
	// nothing that a context can cancel, and the Saver gets no deadline.
	ctx := context.Background()
	var errs []error
	if c.hold != nil {
		errs = append(errs, c.save(ctx))
		_ = c.hold.Close()
		c.hold = nil
	}
	if c.mod != nil {
		errs = append(errs, c.mod.close(ctx))
		c.mod = nil
	}
	return errors.Join(errs...)
}

// save calls the Saver with the content of a database that the Loader gave,
// if the content changed. c.mu must be held.
func (c *Connector) save(ctx context.Context) error {
	save := saver()
	if !c.loaded || save == nil {
		return nil
	}
	sum, data, err := c.hold.digest(ctx)
	if err != nil {
		return fmt.Errorf("reading %s: %w", c.cfg.Name, err)
	}
	if sum == c.sum {
		return nil
	}
	if err := save(ctx, c.cfg.Name, data); err != nil {
		return fmt.Errorf("saving %s: %w", c.cfg.Name, err)
	}
	c.sum = sum
	return nil
}
