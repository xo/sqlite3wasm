package sqlite3wasm_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/xo/sqlite3wasm"
)

// These tests run the driver on wazero. The test module runs the same
// statements in a browser (D5).

func openDB(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open(sqlite3wasm.Name, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, ":memory:")
	db.SetMaxOpenConns(1)
	_, err := db.ExecContext(ctx, `CREATE TABLE t (
		i INTEGER, f REAL, s TEXT, b BLOB, ok BOOLEAN, at TIMESTAMP, n INTEGER, x
	)`)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 29, 6, 30, 0, 123456789, time.UTC)
	want := []any{int64(-1 << 62), 3.25, "héllo\x00world", []byte{0, 1, 2, 255}, true, at, nil, "any"}
	res, err := db.ExecContext(ctx, `INSERT INTO t VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, want...)
	if err != nil {
		t.Fatal(err)
	}
	if id, _ := res.LastInsertId(); id != 1 {
		t.Errorf("expected the row id 1, got %d", id)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Errorf("expected 1 changed row, got %d", n)
	}
	rows, err := db.QueryContext(ctx, `SELECT i, f, s, b, ok, at, n, x FROM t`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"INTEGER", "REAL", "TEXT", "BLOB", "BOOLEAN", "TIMESTAMP", "INTEGER", ""}
	for i, ct := range types {
		if ct.DatabaseTypeName() != names[i] {
			t.Errorf("column %d: expected the type %q, got %q", i, names[i], ct.DatabaseTypeName())
		}
	}
	if !rows.Next() {
		t.Fatalf("expected a row: %v", rows.Err())
	}
	got := make([]any, len(want))
	ptrs := make([]any, len(want))
	for i := range got {
		ptrs[i] = &got[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		t.Fatal(err)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("column %d: expected %#v, got %#v", i, want[i], got[i])
		}
	}
	if rows.Next() {
		t.Error("expected one row")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestExecRunsEveryStatement(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, ":memory:")
	db.SetMaxOpenConns(1)
	_, err := db.ExecContext(ctx, `
		CREATE TABLE a (v);
		INSERT INTO a VALUES (?);
		-- a comment
		INSERT INTO a VALUES (?), (?);
	`, 1, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT sum(v) FROM a`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 6 {
		t.Errorf("expected 6, got %d", n)
	}
}

func TestErrorCarriesTheCode(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, ":memory:")
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, `CREATE TABLE u (k PRIMARY KEY); INSERT INTO u VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	_, err := db.ExecContext(ctx, `INSERT INTO u VALUES (1)`)
	if !errors.Is(err, sqlite3wasm.ErrConstraint) {
		t.Fatalf("expected a constraint error, got %v", err)
	}
	var e *sqlite3wasm.Error
	if !errors.As(err, &e) || e.ExtendedCode != 1555 {
		t.Fatalf("expected the extended code 1555, got %#v", e)
	}
	if want := "ERROR:  SQLITE_CONSTRAINT: UNIQUE constraint failed: u.k\nDETAIL:  extended code 1555"; e.ErrVerbose("") != want {
		t.Errorf("expected\n%s\ngot\n%s", want, e.ErrVerbose(""))
	}
	_, err = db.ExecContext(ctx, `SELEC 1`)
	if !errors.Is(err, sqlite3wasm.ErrError) {
		t.Errorf("expected a syntax error, got %v", err)
	}
}

func TestCancelInterruptsAStatement(t *testing.T) {
	t.Parallel()
	db := openDB(t, ":memory:")
	db.SetMaxOpenConns(1)
	// The first connection compiles the module, which is slow under -race.
	if err := db.PingContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	var n int64
	err := db.QueryRowContext(ctx, `WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM c)
		SELECT count(*) FROM c`).Scan(&n)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected the deadline error, got %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("the statement ran %v after its deadline", d)
	}
	// the connection still works
	if err := db.QueryRowContext(t.Context(), `SELECT 1`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("expected 1, got %d and %v", n, err)
	}
}

func TestMemdbIsSharedByTheConnections(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, "sqlite3wasm:shared.db?pragma=foreign_keys(1)")
	c1, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Close()
	c2, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	if _, err := c1.ExecContext(ctx, `CREATE TABLE s (v); INSERT INTO s VALUES (42)`); err != nil {
		t.Fatal(err)
	}
	var v int
	if err := c2.QueryRowContext(ctx, `SELECT v FROM s`).Scan(&v); err != nil || v != 42 {
		t.Fatalf("expected 42 on the second connection, got %d and %v", v, err)
	}
	var fk int
	if err := c2.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("expected the pragma to be set, got %d and %v", fk, err)
	}
}

func TestSerializeAndDeserialize(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	src := openDB(t, ":memory:")
	c, err := src.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.ExecContext(ctx, `CREATE TABLE d (v TEXT); INSERT INTO d VALUES ('northwind')`); err != nil {
		t.Fatal(err)
	}
	var data []byte
	err = c.Raw(func(dc any) error {
		var err error
		data, err = dc.(*sqlite3wasm.Conn).Serialize(ctx, "main")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(data, []byte("SQLite format 3\x00")) {
		t.Fatalf("expected a database file, got %q", data[:min(len(data), 16)])
	}
	dst := openDB(t, "image.db")
	d, err := dst.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	err = d.Raw(func(dc any) error {
		return dc.(*sqlite3wasm.Conn).Deserialize(ctx, "main", data)
	})
	if err != nil {
		t.Fatal(err)
	}
	var v string
	if err := d.QueryRowContext(ctx, `SELECT v FROM d`).Scan(&v); err != nil || v != "northwind" {
		t.Fatalf("expected northwind, got %q and %v", v, err)
	}
	if _, err := d.ExecContext(ctx, `INSERT INTO d VALUES ('grows')`); err != nil {
		t.Fatalf("expected the copy to grow: %v", err)
	}
}

// image returns the bytes of a database that holds one table, d, with the
// row v.
func image(t *testing.T, v string) []byte {
	t.Helper()
	ctx := t.Context()
	c, err := openDB(t, ":memory:").Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.ExecContext(ctx, `CREATE TABLE d (v TEXT); INSERT INTO d VALUES (?)`, v); err != nil {
		t.Fatal(err)
	}
	var data []byte
	err = c.Raw(func(dc any) error {
		var err error
		data, err = dc.(*sqlite3wasm.Conn).Serialize(ctx, "main")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// files is a file system in memory for the Loader and the Saver.
type files struct {
	mu    sync.Mutex
	m     map[string][]byte
	saves int
}

func (f *files) load(_ context.Context, name string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if name == "/broken.db" {
		return nil, fs.ErrPermission
	}
	data, ok := f.m[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return data, nil
}

func (f *files) save(_ context.Context, name string, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.m[name] = data
	f.saves++
	return nil
}

func (f *files) count() (int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.m["/new.db"]
	return f.saves, ok
}

// TestLoaderAndSaver is not parallel, because the Loader and the Saver are
// set for the whole process, and a test that runs alone runs before every
// parallel test.
func TestLoaderAndSaver(t *testing.T) {
	ctx := t.Context()
	f := &files{m: map[string][]byte{"/home/user/examples.db": image(t, "examples")}}
	sqlite3wasm.SetLoader(f.load)
	sqlite3wasm.SetSaver(f.save)
	t.Cleanup(func() {
		sqlite3wasm.SetLoader(nil)
		sqlite3wasm.SetSaver(nil)
	})
	// A file loads, and reading it saves nothing.
	db := openDB(t, "/home/user/examples.db")
	var v string
	if err := db.QueryRowContext(ctx, `SELECT group_concat(v) FROM d`).Scan(&v); err != nil || v != "examples" {
		t.Fatalf("expected examples, got %q and %v", v, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// A name with no file starts empty, and is saved only after a change.
	if err := openDB(t, "new.db").Close(); err != nil {
		t.Fatal(err)
	}
	if n, ok := f.count(); n != 0 || ok {
		t.Fatalf("expected no save of an unchanged database, got %d saves", n)
	}
	db = openDB(t, "new.db")
	if _, err := db.ExecContext(ctx, `CREATE TABLE t (a INTEGER); INSERT INTO t VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if n, ok := f.count(); n != 1 || !ok {
		t.Fatalf("expected one save of /new.db, got %d saves", n)
	}
	// The saved database loads again.
	var n int
	if err := openDB(t, "/new.db").QueryRowContext(ctx, `SELECT count(*) FROM t`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("expected 1 row in the saved database, got %d and %v", n, err)
	}
	// An error of the loader fails the open.
	if err := openDB(t, "broken.db").PingContext(ctx); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("expected the error of the loader, got %v", err)
	}
}

func TestPreloadIsSharedAndStartsEachDBAgain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	if err := sqlite3wasm.Preload("preload.db", image(t, "northwind")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlite3wasm.Preload("preload.db", nil) })
	db := openDB(t, "sqlite3wasm:/preload.db")
	c1, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Close()
	c2, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	if _, err := c1.ExecContext(ctx, `INSERT INTO d VALUES ('written')`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := c2.QueryRowContext(ctx, `SELECT count(*) FROM d`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("expected 2 rows on the second connection, got %d and %v", n, err)
	}
	// Every connection closes, and the database stays.
	_ = c1.Close()
	_ = c2.Close()
	db.SetMaxIdleConns(0)
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM d`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("expected 2 rows after every connection closed, got %d and %v", n, err)
	}
	// A new sql.DB starts from the preloaded data again.
	var v string
	err = openDB(t, "preload.db").QueryRowContext(ctx, `SELECT group_concat(v) FROM d`).Scan(&v)
	if err != nil || v != "northwind" {
		t.Fatalf("expected northwind in a new sql.DB, got %q and %v", v, err)
	}
}

func TestPreloadRefusesAPrivateName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", ":memory:"} {
		if err := sqlite3wasm.Preload(name, []byte("x")); !errors.Is(err, sqlite3wasm.ErrPreloadName) {
			t.Errorf("%q: expected the name error, got %v", name, err)
		}
	}
}

func TestPreloadRemoved(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	if err := sqlite3wasm.Preload("removed.db", image(t, "gone")); err != nil {
		t.Fatal(err)
	}
	if err := sqlite3wasm.Preload("/removed.db", nil); err != nil {
		t.Fatal(err)
	}
	var n int
	err := openDB(t, "removed.db").QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema`).Scan(&n)
	if err != nil || n != 0 {
		t.Fatalf("expected an empty database, got %d tables and %v", n, err)
	}
}

func TestPreloadOfABadImageFails(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	if err := sqlite3wasm.Preload("bad.db", []byte("not a database")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlite3wasm.Preload("bad.db", nil) })
	err := openDB(t, "bad.db").PingContext(ctx)
	if !errors.Is(err, sqlite3wasm.ErrNotADB) {
		t.Fatalf("expected the not a database error, got %v", err)
	}
}

func TestReadOnlyTransactionRefusesAWrite(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, ":memory:")
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, `CREATE TABLE r (v)`); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO r VALUES (1)`); !errors.Is(err, sqlite3wasm.ErrReadOnly) {
		t.Errorf("expected a read only error, got %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO r VALUES (1)`); err != nil {
		t.Errorf("expected a write after the transaction to work: %v", err)
	}
	if _, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted}); !errors.Is(err, sqlite3wasm.ErrIsolation) {
		t.Errorf("expected the isolation error, got %v", err)
	}
}

func TestAutoCommit(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, ":memory:")
	c, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	auto := func() bool {
		var v bool
		_ = c.Raw(func(dc any) error {
			v = dc.(*sqlite3wasm.Conn).AutoCommit()
			return nil
		})
		return v
	}
	if !auto() {
		t.Error("expected autocommit outside a transaction")
	}
	if _, err := c.ExecContext(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	if auto() {
		t.Error("expected no autocommit inside a transaction")
	}
}

func TestPreparedStatementRunsTwice(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openDB(t, ":memory:")
	db.SetMaxOpenConns(1)
	stmt, err := db.PrepareContext(ctx, `SELECT ? * 2, sqlite_version()`)
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	for i := range int64(3) {
		var n int64
		var v string
		if err := stmt.QueryRowContext(ctx, i).Scan(&n, &v); err != nil {
			t.Fatal(err)
		}
		if n != i*2 || v == "" {
			t.Errorf("expected %d and a version, got %d and %q", i*2, n, v)
		}
	}
}

func TestParseDSNRoundTrip(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		in   string
		want sqlite3wasm.Config
	}{
		{"", sqlite3wasm.Config{}},
		{":memory:", sqlite3wasm.Config{Name: ":memory:"}},
		{"sqlite3wasm::memory:", sqlite3wasm.Config{Name: ":memory:"}},
		{"northwind.db", sqlite3wasm.Config{Name: "/northwind.db"}},
		{"/a/b c.db?pragma=foreign_keys(0)&pragma=cache_size(10)", sqlite3wasm.Config{
			Name: "/a/b c.db", Pragmas: []string{"foreign_keys(0)", "cache_size(10)"},
		}},
	} {
		got, err := sqlite3wasm.ParseDSN(tt.in)
		if err != nil {
			t.Fatalf("%q: %v", tt.in, err)
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%q: expected %#v, got %#v", tt.in, tt.want, got)
		}
		again, err := sqlite3wasm.ParseDSN(sqlite3wasm.FormatDSN(got))
		if err != nil || !reflect.DeepEqual(again, got) {
			t.Errorf("%q: formatting and parsing gave %#v and %v", tt.in, again, err)
		}
	}
	if _, err := sqlite3wasm.ParseDSN("x.db?_loc=auto"); !errors.Is(err, sqlite3wasm.ErrUnknownKey) {
		t.Errorf("expected the unknown key error, got %v", err)
	}
}

func FuzzParseDSN(f *testing.F) {
	for _, s := range []string{"", ":memory:", "a.db?pragma=x", "sqlite3wasm:/b?pragma=y&pragma=z", "%zz"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, dsn string) {
		cfg, err := sqlite3wasm.ParseDSN(dsn)
		if err != nil {
			return
		}
		again, err := sqlite3wasm.ParseDSN(sqlite3wasm.FormatDSN(cfg))
		if err != nil {
			t.Fatalf("%q: parsing the formatted name: %v", dsn, err)
		}
		if fmt.Sprint(again) != fmt.Sprint(cfg) {
			t.Fatalf("%q: expected %#v, got %#v", dsn, cfg, again)
		}
	})
}
