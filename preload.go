package sqlite3wasm

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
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

// Loader returns the content of the database file name, for a database that
// no Preload names. name is the name as Config holds it, with a slash in
// front. To start an empty database, return nil data, or an error that
// matches fs.ErrNotExist. Any other error fails the open.
type Loader func(ctx context.Context, name string) ([]byte, error)

// Saver writes data, the content of a database that a Loader loaded, to the
// file name. The connector calls it when it closes, which database/sql does
// when the DB closes, and only when the content changed.
type Saver func(ctx context.Context, name string, data []byte) error

// storage holds the Loader and the Saver. Like preloads, only the program
// that starts a client sets them (D11).
var storage struct {
	mu   sync.Mutex
	load Loader
	save Saver
}

// SetLoader makes load the source of a memdb database that no Preload names,
// such as a file of the file system of the program. The first connection of
// each connector loads the database once, and every connection of that
// connector then shares it. SetLoader(nil) removes the loader.
//
// Call it from the program that starts the client, before the client opens
// a database, and never from init. A loader is one for the whole process, so
// the client passes an absolute name, such as /home/user/examples.db. A
// relative name is not resolved against a directory, and gets a slash in
// front, as ParseDSN gives it.
func SetLoader(load Loader) {
	storage.mu.Lock()
	defer storage.mu.Unlock()
	storage.load = load
}

// SetSaver makes save the place where a database that the loader loaded is
// written when its connector closes, if its content changed. A database that
// Preload names is not saved. SetSaver(nil) removes the saver. Call it as
// SetLoader is called.
func SetSaver(save Saver) {
	storage.mu.Lock()
	defer storage.mu.Unlock()
	storage.save = save
}

// loader returns the Loader, or nil.
func loader() Loader {
	storage.mu.Lock()
	defer storage.mu.Unlock()
	return storage.load
}

// saver returns the Saver, or nil.
func saver() Saver {
	storage.mu.Lock()
	defer storage.mu.Unlock()
	return storage.save
}

// loadFile calls load for name and returns the content, or nil for an empty
// database.
func loadFile(ctx context.Context, load Loader, name string) ([]byte, error) {
	data, err := load(ctx, name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("loading %s: %w", name, err)
	}
	return data, nil
}

// digest returns the SHA-256 of the content of the main database of the
// connection, which tells whether a change needs saving.
func (c *Conn) digest(ctx context.Context) ([sha256.Size]byte, []byte, error) {
	data, err := c.Serialize(ctx, "main")
	if err != nil {
		return [sha256.Size]byte{}, nil, err
	}
	return sha256.Sum256(data), data, nil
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
