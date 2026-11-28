package sqlite3wasm

import (
	"context"
	"database/sql"
	"database/sql/driver"
)

// tx is a transaction.
type tx struct {
	c        *Conn
	readOnly bool
}

// Begin starts a transaction.
func (c *Conn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

// BeginTx starts a transaction. SQLite has one isolation level, which is
// serializable, so any other level is an error. A read only transaction sets
// PRAGMA query_only for its length, so that a statement that writes fails.
func (c *Conn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	switch sql.IsolationLevel(opts.Isolation) {
	case sql.LevelDefault, sql.LevelSerializable:
	default:
		return nil, ErrIsolation
	}
	if _, err := c.ExecContext(ctx, "BEGIN", nil); err != nil {
		return nil, err
	}
	if opts.ReadOnly {
		if _, err := c.ExecContext(ctx, "PRAGMA query_only = 1", nil); err != nil {
			_, _ = c.ExecContext(ctx, "ROLLBACK", nil)
			return nil, err
		}
	}
	return &tx{c: c, readOnly: opts.ReadOnly}, nil
}

// Commit commits the transaction.
func (t *tx) Commit() error {
	return t.end("COMMIT")
}

// Rollback rolls the transaction back.
func (t *tx) Rollback() error {
	return t.end("ROLLBACK")
}

// end runs stmt and clears query_only if the transaction set it.
func (t *tx) end(stmt string) error {
	// database/sql gives Commit and Rollback no context.
	ctx := context.Background()
	_, err := t.c.ExecContext(ctx, stmt, nil)
	if t.readOnly {
		if _, perr := t.c.ExecContext(ctx, "PRAGMA query_only = 0", nil); err == nil {
			err = perr
		}
	}
	return err
}
