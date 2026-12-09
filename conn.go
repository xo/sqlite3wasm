package sqlite3wasm

import (
	"context"
	"database/sql/driver"
	"encoding/binary"
	"fmt"
	"sync/atomic"
)

// Conn is a connection to one database in the module of its connector. A
// caller reaches the methods that are not part of database/sql through
// sql.Conn.Raw:
//
//	err := c.Raw(func(dc any) error {
//		return dc.(*sqlite3wasm.Conn).Deserialize(ctx, "main", data)
//	})
type Conn struct {
	mod    *module
	db     uint32
	id     int32
	watchp uint32
	memory bool
}

var (
	_ driver.Conn               = (*Conn)(nil)
	_ driver.ConnBeginTx        = (*Conn)(nil)
	_ driver.ConnPrepareContext = (*Conn)(nil)
	_ driver.ExecerContext      = (*Conn)(nil)
	_ driver.QueryerContext     = (*Conn)(nil)
	_ driver.Pinger             = (*Conn)(nil)
	_ driver.Validator          = (*Conn)(nil)
	_ driver.NamedValueChecker  = (*Conn)(nil)
)

// open opens a connection to filename.
func open(ctx context.Context, mod *module, filename string, memory bool) (*Conn, error) {
	mod.mu.Lock()
	defer mod.mu.Unlock()
	name, err := mod.alloc(ctx, []byte(filename), true)
	if err != nil {
		return nil, err
	}
	defer mod.free(ctx, name)
	flags := uint32(openReadWrite | openCreate | openURI | openExResCode)
	if memory {
		flags |= openMemory
	}
	rc, err := mod.call(ctx, fnOpen, name, mod.scratch, flags, 0)
	if err != nil {
		return nil, err
	}
	db := mod.u32(mod.scratch)
	if rc != codeOK {
		err := mod.lastError(ctx, db, rc)
		if db != 0 {
			_, _ = mod.call(ctx, fnClose, db)
		}
		return nil, fmt.Errorf("opening %s: %w", filename, err)
	}
	c := &Conn{mod: mod, db: db, memory: memory}
	c.id, _ = mod.flag()
	w := make([]byte, watchSize)
	binary.LittleEndian.PutUint32(w, uint32(c.id))
	if c.watchp, err = mod.alloc(ctx, w, false); err != nil {
		_, _ = mod.call(ctx, fnClose, db)
		return nil, err
	}
	if _, err := mod.call(ctx, fnWatch, db, c.watchp); err != nil {
		mod.free(ctx, c.watchp)
		_, _ = mod.call(ctx, fnClose, db)
		return nil, err
	}
	return c, nil
}

// watchSize is the size of the xoWatch of xo.c: the connection id, four
// bytes of padding and the deadline.
const watchSize = 16

// watch makes ctx stop the statement that the connection runs, and returns
// the function that stops that. c.mod.mu must be held when watch and the
// function it returns are called.
//
// A deadline goes into the module, which reads the clock itself, so it works
// in a browser too. A cancellation sets a flag that the module asks the host
// for. In a browser nothing can set that flag while SQLite runs. Each
// statement gets a flag of its own, so that a context that ends late cannot
// stop the next statement.
func (c *Conn) watch(ctx context.Context) func() {
	f := new(atomic.Bool)
	c.mod.flags.Store(c.id, f)
	deadline := deadlineMillis(ctx)
	c.setDeadline(deadline)
	if ctx.Done() == nil {
		return func() {}
	}
	stop := context.AfterFunc(ctx, func() { f.Store(true) })
	return func() {
		stop()
		if deadline != 0 {
			c.setDeadline(0)
		}
	}
}

// setDeadline writes the deadline of the next statement into the module.
func (c *Conn) setDeadline(ms int64) {
	if c.mod.m != nil {
		c.mod.m.write(c.watchp+8, binary.LittleEndian.AppendUint64(nil, uint64(ms)))
	}
}

// Close closes the connection. A second call does nothing.
func (c *Conn) Close() error {
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if c.db == 0 {
		return nil
	}
	db := c.db
	c.db = 0
	c.mod.flags.Delete(c.id)
	if c.mod.m == nil {
		return nil
	}
	ctx := context.Background()
	rc, err := c.mod.call(ctx, fnClose, db)
	c.mod.free(ctx, c.watchp)
	if err != nil {
		return err
	}
	if rc != codeOK {
		return c.mod.lastError(ctx, 0, rc)
	}
	return nil
}

// IsValid reports whether the connection can run a statement.
func (c *Conn) IsValid() bool {
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	return c.db != 0 && c.mod.m != nil
}

// Ping reports an error if the connection is closed.
func (c *Conn) Ping(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !c.IsValid() {
		return driver.ErrBadConn
	}
	return nil
}

// CheckNamedValue takes the types that the driver binds itself, and returns
// driver.ErrSkip for the rest, so that database/sql converts them.
func (*Conn) CheckNamedValue(nv *driver.NamedValue) error {
	if nv.Name != "" {
		return ErrNamed
	}
	return checkValue(nv)
}

// Prepare prepares a statement.
func (c *Conn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

// PrepareContext prepares the first statement of query. The rest of query is
// ignored.
func (c *Conn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	return c.prepareStmt(ctx, query)
}

// prepareStmt prepares the first statement of query.
func (c *Conn) prepareStmt(ctx context.Context, query string) (*Stmt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if err := c.check(); err != nil {
		return nil, err
	}
	sql, err := c.mod.alloc(ctx, []byte(query), true)
	if err != nil {
		return nil, err
	}
	defer c.mod.free(ctx, sql)
	stmt, _, err := c.prepare(ctx, sql, uint32(len(query)))
	if err != nil {
		return nil, err
	}
	s := &Stmt{c: c, stmt: stmt}
	if stmt != 0 {
		n, err := c.mod.call(ctx, fnBindParameterCount, stmt)
		if err != nil {
			return nil, err
		}
		s.numInput = int(n)
	}
	return s, nil
}

// check returns an error if the connection or its module is closed. c.mod.mu
// must be held.
func (c *Conn) check() error {
	if c.db == 0 || c.mod.m == nil {
		return driver.ErrBadConn
	}
	return nil
}

// prepare prepares the statement that starts at sql, which is n bytes long,
// and returns it with the length of what it read. The statement is 0 if that
// was only space or comments. c.mod.mu must be held.
func (c *Conn) prepare(ctx context.Context, sql, n uint32) (uint32, uint32, error) {
	stmtOut, tailOut := c.mod.scratch+8, c.mod.scratch+12
	rc, err := c.mod.call(ctx, fnPrepare, c.db, sql, n, 0, stmtOut, tailOut)
	if err != nil {
		return 0, 0, err
	}
	if rc != codeOK {
		return 0, 0, c.mod.lastError(ctx, c.db, rc)
	}
	stmt, tail := c.mod.u32(stmtOut), c.mod.u32(tailOut)
	return stmt, tail - sql, nil
}

// ExecContext runs every statement of query. The arguments are bound in order,
// each statement taking as many as it has parameters.
func (c *Conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if err := c.check(); err != nil {
		return nil, err
	}
	defer c.watch(ctx)()
	text := []byte(query)
	sql, err := c.mod.alloc(ctx, text, true)
	if err != nil {
		return nil, err
	}
	defer c.mod.free(ctx, sql)
	var res result
	for off := uint32(0); off < uint32(len(text)); {
		stmt, n, err := c.prepare(ctx, sql+off, uint32(len(text))-off)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			break
		}
		off += n
		if stmt == 0 {
			continue
		}
		res, args, err = c.run(ctx, stmt, args)
		_, ferr := c.mod.call(ctx, fnFinalize, stmt)
		if err != nil {
			return nil, err
		}
		if ferr != nil {
			return nil, ferr
		}
	}
	if len(args) != 0 {
		return nil, fmt.Errorf("running the statement: %d arguments are left over: %w", len(args), ErrArguments)
	}
	return res, nil
}

// run binds the arguments that stmt takes, steps it to the end and returns
// its result with the arguments that are left. c.mod.mu must be held.
func (c *Conn) run(ctx context.Context, stmt uint32, args []driver.NamedValue) (result, []driver.NamedValue, error) {
	n, err := c.mod.call(ctx, fnBindParameterCount, stmt)
	if err != nil {
		return result{}, nil, err
	}
	if int(n) > len(args) {
		return result{}, nil, fmt.Errorf("binding %d arguments to %d parameters: %w", len(args), n, ErrArguments)
	}
	if err := c.bind(ctx, stmt, args[:n]); err != nil {
		return result{}, nil, err
	}
	for {
		rc, err := c.mod.call(ctx, fnStep, stmt, c.mod.scratch)
		if err != nil {
			return result{}, nil, err
		}
		if rc == codeDone {
			break
		}
		if rc != codeRow {
			return result{}, nil, c.mod.lastError(ctx, c.db, rc)
		}
	}
	res, err := c.result(ctx)
	return res, args[n:], err
}

// bind binds args to stmt in one call. c.mod.mu must be held.
func (c *Conn) bind(ctx context.Context, stmt uint32, args []driver.NamedValue) error {
	if len(args) == 0 {
		return nil
	}
	buf, err := encodeArgs(args)
	if err != nil {
		return err
	}
	ptr, err := c.mod.alloc(ctx, buf, false)
	if err != nil {
		return err
	}
	defer c.mod.free(ctx, ptr)
	rc, err := c.mod.call(ctx, fnBind, stmt, ptr, uint32(len(buf)))
	if err != nil {
		return err
	}
	if rc != codeOK {
		return c.mod.lastError(ctx, c.db, rc)
	}
	return nil
}

// result reads the last inserted row id and the count of changed rows.
// c.mod.mu must be held.
func (c *Conn) result(ctx context.Context) (result, error) {
	out := c.mod.scratch + 16
	if _, err := c.mod.call(ctx, fnResult, c.db, out); err != nil {
		return result{}, err
	}
	b := c.mod.m.read(out, 16)
	return result{
		id:      int64(binary.LittleEndian.Uint64(b)),
		changes: int64(binary.LittleEndian.Uint64(b[8:])),
	}, nil
}

// QueryContext runs the first statement of query and returns its rows. The
// rest of query is ignored.
func (c *Conn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	st, err := c.prepareStmt(ctx, query)
	if err != nil {
		return nil, err
	}
	rows, err := st.query(ctx, args, true)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	return rows, nil
}

// AutoCommit reports whether the connection is outside a transaction. usql
// shows the state of the transaction in its prompt from this.
func (c *Conn) AutoCommit() bool {
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if c.check() != nil {
		return true
	}
	v, err := c.mod.call(context.Background(), fnGetAutocommit, c.db)
	return err != nil || v != 0
}

// Version returns the release of SQLite, such as 3.55.0.
func (c *Conn) Version(ctx context.Context) (string, error) {
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if err := c.check(); err != nil {
		return "", err
	}
	return c.mod.version(ctx)
}

// Deserialize replaces the database schema, such as "main", with a copy of
// data, which is the content of a database file. The copy stays in memory and
// can grow. Load a database that a page fetched this way.
func (c *Conn) Deserialize(ctx context.Context, schema string, data []byte) error {
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if err := c.check(); err != nil {
		return err
	}
	s, err := c.mod.alloc(ctx, []byte(schema), true)
	if err != nil {
		return err
	}
	defer c.mod.free(ctx, s)
	p, err := c.mod.alloc(ctx, data, false)
	if err != nil {
		return err
	}
	defer c.mod.free(ctx, p)
	rc, err := c.mod.call(ctx, fnDeserialize, c.db, s, p, uint32(len(data)))
	if err != nil {
		return err
	}
	if rc != codeOK {
		return fmt.Errorf("deserializing %s: %w", schema, c.mod.lastError(ctx, c.db, rc))
	}
	return nil
}

// Serialize returns the content of the database schema, such as "main", in
// the format of a database file.
func (c *Conn) Serialize(ctx context.Context, schema string) ([]byte, error) {
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if err := c.check(); err != nil {
		return nil, err
	}
	s, err := c.mod.alloc(ctx, []byte(schema), true)
	if err != nil {
		return nil, err
	}
	defer c.mod.free(ctx, s)
	c.mod.m.write(c.mod.scratch, make([]byte, 8))
	rc, err := c.mod.call(ctx, fnSerialize, c.db, s, c.mod.scratch)
	if err != nil {
		return nil, err
	}
	if rc != codeOK {
		return nil, fmt.Errorf("serializing %s: %w", schema, c.mod.lastError(ctx, c.db, rc))
	}
	ptr := c.mod.u32(c.mod.scratch)
	data := c.mod.out()
	if ptr != 0 {
		_, _ = c.mod.call(ctx, fnSqliteFree, ptr)
	}
	return data, nil
}

// result is the result of a statement.
type result struct {
	id, changes int64
}

// LastInsertId returns the row id of the last row that an INSERT added on the
// connection.
func (r result) LastInsertId() (int64, error) { return r.id, nil }

// RowsAffected returns the count of rows that the last statement changed.
func (r result) RowsAffected() (int64, error) { return r.changes, nil }

// Stmt is a prepared statement.
type Stmt struct {
	c        *Conn
	stmt     uint32
	numInput int
}

var (
	_ driver.Stmt             = (*Stmt)(nil)
	_ driver.StmtExecContext  = (*Stmt)(nil)
	_ driver.StmtQueryContext = (*Stmt)(nil)
)

// Close finalizes the statement. A second call does nothing.
func (s *Stmt) Close() error {
	mod := s.c.mod
	mod.mu.Lock()
	defer mod.mu.Unlock()
	return s.finalize()
}

// finalize finalizes the statement. mod.mu must be held.
func (s *Stmt) finalize() error {
	if s.stmt == 0 || s.c.mod.m == nil {
		s.stmt = 0
		return nil
	}
	stmt := s.stmt
	s.stmt = 0
	_, err := s.c.mod.call(context.Background(), fnFinalize, stmt)
	return err
}

// NumInput returns the number of parameters.
func (s *Stmt) NumInput() int { return s.numInput }

// Exec runs the statement.
func (s *Stmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.ExecContext(context.Background(), named(args))
}

// Query runs the statement.
func (s *Stmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.QueryContext(context.Background(), named(args))
}

// ExecContext runs the statement and steps it to the end.
func (s *Stmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c := s.c
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if err := c.check(); err != nil {
		return nil, err
	}
	if s.stmt == 0 {
		return result{}, nil
	}
	defer c.watch(ctx)()
	if err := s.reset(ctx); err != nil {
		return nil, err
	}
	res, _, err := c.run(ctx, s.stmt, args)
	if rerr := s.reset(ctx); err == nil && rerr != nil {
		return nil, rerr
	}
	return res, err
}

// QueryContext runs the statement and returns its rows.
func (s *Stmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	return s.query(ctx, args, false)
}

// query runs the statement. If own is true, the rows finalize the statement
// when they close.
func (s *Stmt) query(ctx context.Context, args []driver.NamedValue, own bool) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c := s.c
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if err := c.check(); err != nil {
		return nil, err
	}
	if s.stmt == 0 {
		return &Rows{s: s, own: own, done: true}, nil
	}
	if err := s.reset(ctx); err != nil {
		return nil, err
	}
	if err := c.bind(ctx, s.stmt, args); err != nil {
		return nil, err
	}
	cols, err := s.columns(ctx)
	if err != nil {
		return nil, err
	}
	return &Rows{s: s, own: own, cols: cols, stop: c.watch(ctx), cause: func() error { return stopped(ctx) }}, nil
}

// reset resets the statement and clears its arguments. mod.mu must be held.
func (s *Stmt) reset(ctx context.Context) error {
	if _, err := s.c.mod.call(ctx, fnReset, s.stmt); err != nil {
		return err
	}
	_, err := s.c.mod.call(ctx, fnClearBindings, s.stmt)
	return err
}

// columns reads the names and the declared types of the columns. mod.mu must
// be held.
func (s *Stmt) columns(ctx context.Context) ([]column, error) {
	mod := s.c.mod
	rc, err := mod.call(ctx, fnColumns, s.stmt, mod.scratch)
	if err != nil {
		return nil, err
	}
	if rc != codeOK {
		return nil, mod.lastError(ctx, s.c.db, rc)
	}
	return decodeColumns(mod.out())
}

// named turns the values of the old interface into named values.
func named(args []driver.Value) []driver.NamedValue {
	out := make([]driver.NamedValue, len(args))
	for i, v := range args {
		out[i] = driver.NamedValue{Ordinal: i + 1, Value: v}
	}
	return out
}
