package sqlite3wasm

import (
	"context"
	"fmt"
	"sync"
)

// preloads holds the data that Preload registered, by the name that Config
// holds. It is the one state in the package that a caller sets, and only the
// program that starts a client sets it (D9).
var preloads struct {
	mu sync.Mutex
	m  map[string][]byte
}

// Preload makes data the starting content of the memdb database name. data
// is the content of a database file, such as one that a page fetched. The
// first connection of each connector that opens name loads a copy of data,
// and every connection of that connector then shares it. Writes change only
// that copy, so each new sql.DB starts from data again.
//
// Call it before the client opens the database, from the program that starts
// the client and never from init. A client such as usql then opens
// sqlite3wasm:northwind.db as it opens any other database, and knows nothing
// of the preload.
//
// Preload copies data. Preload(name, nil) removes the entry. A name is
// normalized as ParseDSN normalizes it, so "northwind.db" and
// "/northwind.db" are one database. An empty name and ":memory:" are an
// error, because no other connection can share such a database.
func Preload(name string, data []byte) error {
	n := normalizeName(name)
	if n == "" || n == memoryName {
		return fmt.Errorf("preloading %q: %w", name, ErrPreloadName)
	}
	preloads.mu.Lock()
	defer preloads.mu.Unlock()
	if data == nil {
		delete(preloads.m, n)
		return nil
	}
	if preloads.m == nil {
		preloads.m = make(map[string][]byte)
	}
	preloads.m[n] = append([]byte(nil), data...)
	return nil
}

// preloaded returns the data that Preload registered for name, or nil.
func preloaded(name string) []byte {
	preloads.mu.Lock()
	defer preloads.mu.Unlock()
	return preloads.m[name]
}

// load copies data into the main database of the connection. It works on a
// memdb database that other connections share.
func (c *Conn) load(ctx context.Context, data []byte) error {
	c.mod.mu.Lock()
	defer c.mod.mu.Unlock()
	if err := c.check(); err != nil {
		return err
	}
	s, err := c.mod.alloc(ctx, []byte("main"), true)
	if err != nil {
		return err
	}
	defer c.mod.free(ctx, s)
	p, err := c.mod.alloc(ctx, data, false)
	if err != nil {
		return err
	}
	defer c.mod.free(ctx, p)
	rc, err := c.mod.call(ctx, fnLoad, c.db, s, p, uint32(len(data)))
	if err != nil {
		return err
	}
	if rc != codeOK {
		return c.mod.lastError(ctx, c.db, rc)
	}
	return nil
}
