package sqlite3wasm

import (
	"context"
	"database/sql/driver"
	"io"
	"reflect"
)

// Rows is the result of a query. Each call to Next makes one call into the
// module and one copy of the row.
type Rows struct {
	s    *Stmt
	own  bool
	cols []column
	stop func()
	// cause returns the error of the context of the query. Next takes no
	// context, so it asks this whether SQLite stopped for a cancellation.
	cause func() error
	done  bool
}

var (
	_ driver.Rows                           = (*Rows)(nil)
	_ driver.RowsColumnTypeDatabaseTypeName = (*Rows)(nil)
	_ driver.RowsColumnTypeScanType         = (*Rows)(nil)
	_ driver.RowsColumnTypeNullable         = (*Rows)(nil)
)

// Columns returns the names of the columns.
func (r *Rows) Columns() []string {
	out := make([]string, len(r.cols))
	for i, c := range r.cols {
		out[i] = c.name
	}
	return out
}

// ColumnTypeDatabaseTypeName returns the declared type of the column in upper
// case, such as INTEGER or VARCHAR(10). It is empty for an expression, which
// has no declared type.
func (r *Rows) ColumnTypeDatabaseTypeName(i int) string {
	return r.cols[i].typeName()
}

// ColumnTypeScanType returns the Go type that the declared type of the column
// gives a value that is not NULL. It is the type of any for a column with no
// declared type, because SQLite gives each value its own type.
func (r *Rows) ColumnTypeScanType(i int) reflect.Type {
	return r.cols[i].scanType()
}

// ColumnTypeNullable reports that SQLite does not say whether a column of a
// result can be NULL.
func (*Rows) ColumnTypeNullable(int) (bool, bool) {
	return false, false
}

// Next reads the next row into dest.
func (r *Rows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	c := r.s.c
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if r.s.stmt == 0 || c.check() != nil {
		return ErrClosed
	}
	ctx := context.Background()
	rc, err := c.mod.call(ctx, fnStep, r.s.stmt, c.mod.scratch)
	if err != nil {
		return err
	}
	switch rc {
	case codeRow:
		return decodeRow(c.mod.out(), r.cols, dest)
	case codeDone:
		r.done = true
		return io.EOF
	}
	r.done = true
	if Code(rc&0xff) == ErrInterrupt && r.cause != nil {
		if err := r.cause(); err != nil {
			return err
		}
	}
	return c.mod.lastError(ctx, c.db, rc)
}

// Close resets the statement, or finalizes it if the rows own it.
func (r *Rows) Close() error {
	c := r.s.c
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if r.stop != nil {
		r.stop()
		r.stop = nil
	}
	r.done = true
	if r.own {
		return r.s.finalize()
	}
	if r.s.stmt == 0 || c.check() != nil {
		return nil
	}
	return r.s.reset(context.Background())
}
