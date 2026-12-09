// Command demo runs each argument as a statement on an in-memory database and
// prints every row as values separated by tabs. With no argument it runs
// script, because the page that TinyGo builds for passes no arguments.
// browser_test.go builds it for js/wasm with Go and with TinyGo and runs it in
// Chrome. It is also the smallest example of the driver in a browser.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"

	_ "github.com/xo/sqlite3wasm"
)

// script is what the demo runs when it has no argument.
var script = []string{
	`CREATE TABLE t (id INTEGER PRIMARY KEY, name TEXT, at TIMESTAMP)`,
	`INSERT INTO t (name, at) VALUES ('alpha', '2026-11-29 06:00:00'), ('beta', NULL) RETURNING id`,
	`SELECT id, name, at FROM t ORDER BY id`,
	`SELECT sqlite_version() >= '3.55', sqrt(16), json_extract('{"a":[1,2]}', '$.a[1]')`,
}

func main() {
	stmts := os.Args[1:]
	if len(stmts) == 0 {
		stmts = script
	}
	if err := run(context.Background(), stmts); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	// A TinyGo program in a browser keeps running after main returns while
	// a goroutine of database/sql waits, so the page never learns that it
	// ended. An explicit exit tells it.
	os.Exit(0)
}

func run(ctx context.Context, stmts []string) error {
	db, err := sql.Open("sqlite3wasm", ":memory:")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, s := range stmts {
		if err := query(ctx, db, s); err != nil {
			return fmt.Errorf("running %q: %w", s, err)
		}
	}
	return nil
}

func query(ctx context.Context, db *sql.DB, stmt string) error {
	rows, err := db.QueryContext(ctx, stmt)
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		out := make([]string, len(vals))
		for i, v := range vals {
			if b, ok := v.([]byte); ok {
				v = string(b)
			}
			out[i] = fmt.Sprint(v)
		}
		fmt.Println(strings.Join(out, "\t"))
	}
	return rows.Err()
}
