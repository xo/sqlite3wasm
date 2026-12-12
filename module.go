package sqlite3wasm

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
)

// moduleSHA256 is the SHA-256 of wasm/sqlite3.wasm, which wasm/build.sh
// builds with zig. Change it each time the module is built again. The wazero
// build embeds the module and checks it at the first open, so every test
// fails when the two do not match. A browser build checks the module that it
// fetches (D10).
const moduleSHA256 = "5ec43d048aa42d4931d00911ba739ee0fc487e25efc3101625ccb3829dc91b2c"

// moduleURL is the URL that a browser build fetches the module from.
var moduleURL struct {
	mu  sync.Mutex
	url string
}

// SetModuleURL sets the URL that a program built for a browser fetches the
// module of SQLite from, at the first open. The default is "sqlite3.wasm",
// which the browser resolves against the URL of the page. Copy
// wasm/sqlite3.wasm of this module to that URL. The module is checked
// against its SHA-256 before it runs, so a different file fails the open
// (D10).
//
// Call it from the program that starts the client, before the first open,
// and never from init. A build that is not for a browser embeds the module
// and does not use the URL.
func SetModuleURL(url string) {
	moduleURL.mu.Lock()
	defer moduleURL.mu.Unlock()
	moduleURL.url = url
}

// checkModule returns ErrChecksum if b is not the module that this release
// of the package was built with.
func checkModule(b []byte) error {
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != moduleSHA256 {
		return fmt.Errorf("checking %d bytes with the SHA-256 %s: %w", len(b), got, ErrChecksum)
	}
	return nil
}

// fn names an export of the module. The order matches fnNames.
type fn int

// The exports that the Go side calls. wasm/build.sh exports the functions of
// SQLite in this list, and xo.c exports the ones that start with xo_.
const (
	fnMalloc fn = iota
	fnFree
	fnStrlen
	fnLibversion
	fnOpen
	fnClose
	fnErrmsg
	fnExtendedErrcode
	fnErrstr
	fnPrepare
	fnFinalize
	fnReset
	fnClearBindings
	fnBindParameterCount
	fnColumnCount
	fnGetAutocommit
	fnStmtReadonly
	fnStep
	fnColumns
	fnBind
	fnResult
	fnWatch
	fnDeserialize
	fnSerialize
	fnLoad
	fnSqliteFree
	fnCount
)

// fnNames are the names of the exports, in the order of fn.
var fnNames = [fnCount]string{
	"malloc",
	"free",
	"strlen",
	"sqlite3_libversion",
	"sqlite3_open_v2",
	"sqlite3_close_v2",
	"sqlite3_errmsg",
	"sqlite3_extended_errcode",
	"sqlite3_errstr",
	"sqlite3_prepare_v3",
	"sqlite3_finalize",
	"sqlite3_reset",
	"sqlite3_clear_bindings",
	"sqlite3_bind_parameter_count",
	"sqlite3_column_count",
	"sqlite3_get_autocommit",
	"sqlite3_stmt_readonly",
	"xo_step",
	"xo_columns",
	"xo_bind",
	"xo_result",
	"xo_watch",
	"xo_deserialize",
	"xo_serialize",
	"xo_load",
	"sqlite3_free",
}

// Result codes of SQLite that the driver acts on.
const (
	codeOK   = 0
	codeRow  = 100
	codeDone = 101
)

// Flags of sqlite3_open_v2.
const (
	openReadWrite = 0x00000002
	openCreate    = 0x00000004
	openURI       = 0x00000040
	openMemory    = 0x00000080
	openExResCode = 0x02000000
)

// scratchSize is the size of the scratch area of a module. It holds an
// xoOut, the two integers of xo_result, and the pointers that
// sqlite3_prepare_v3 writes.
const scratchSize = 32

// module is one instance of SQLite and the lock that serializes every call
// into it. One connector owns one module, and every connection of that
// connector shares it, so that a memdb database is shared by the connections
// of one sql.DB (D4).
type module struct {
	mu      sync.Mutex
	m       *machine
	scratch uint32

	nextID int32
	flags  sync.Map // int32 to *atomic.Bool
}

// newModule instantiates SQLite.
func newModule(ctx context.Context) (*module, error) {
	mod := new(module)
	m, err := newMachine(ctx, mod.interrupted)
	if err != nil {
		return nil, err
	}
	mod.m = m
	if mod.scratch, err = m.call(ctx, fnMalloc, scratchSize); err != nil {
		_ = m.close(ctx)
		return nil, err
	}
	if mod.scratch == 0 {
		_ = m.close(ctx)
		return nil, fmt.Errorf("allocating the scratch area: %w", ErrModule)
	}
	return mod, nil
}

// interrupted reports whether the connection id is canceled. The module calls
// it while a statement runs, on the goroutine that holds the lock.
func (mod *module) interrupted(id int32) bool {
	v, _ := mod.flags.Load(id)
	f, ok := v.(*atomic.Bool)
	return ok && f.Load()
}

// flag returns a new connection id and its cancellation flag.
func (mod *module) flag() (int32, *atomic.Bool) {
	id := atomic.AddInt32(&mod.nextID, 1)
	f := new(atomic.Bool)
	mod.flags.Store(id, f)
	return id, f
}

// close frees the module and every database in it.
func (mod *module) close(ctx context.Context) error {
	mod.mu.Lock()
	defer mod.mu.Unlock()
	if mod.m == nil {
		return nil
	}
	err := mod.m.close(ctx)
	mod.m = nil
	return err
}

// The helpers below need mod.mu held.

// call calls an export.
func (mod *module) call(ctx context.Context, f fn, args ...uint32) (uint32, error) {
	if mod.m == nil {
		return 0, ErrClosed
	}
	return mod.m.call(ctx, f, args...)
}

// alloc copies b into memory that the caller frees with free. A string gets
// a NUL after it.
func (mod *module) alloc(ctx context.Context, b []byte, nul bool) (uint32, error) {
	n := uint32(len(b))
	if nul {
		n++
	}
	ptr, err := mod.call(ctx, fnMalloc, max(n, 1))
	if err != nil {
		return 0, err
	}
	if ptr == 0 {
		return 0, fmt.Errorf("allocating %d bytes: %w", n, ErrModule)
	}
	if nul {
		b = append(slices.Clip(b), 0)
	}
	mod.m.write(ptr, b)
	return ptr, nil
}

// free frees memory from alloc.
func (mod *module) free(ctx context.Context, ptr uint32) {
	if ptr != 0 && mod.m != nil {
		_, _ = mod.m.call(ctx, fnFree, ptr)
	}
}

// cstring reads a string that ends in a NUL.
func (mod *module) cstring(ctx context.Context, ptr uint32) (string, error) {
	if ptr == 0 {
		return "", nil
	}
	n, err := mod.call(ctx, fnStrlen, ptr)
	if err != nil {
		return "", err
	}
	return string(mod.m.read(ptr, n)), nil
}

// u32 reads a little endian 32 bit integer.
func (mod *module) u32(ptr uint32) uint32 {
	return binary.LittleEndian.Uint32(mod.m.read(ptr, 4))
}

// out reads the xoOut in the scratch area, which a call that fills a buffer
// writes, and returns a copy of the buffer.
func (mod *module) out() []byte {
	b := mod.m.read(mod.scratch, 8)
	ptr, n := binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:])
	if n == 0 {
		return nil
	}
	return mod.m.read(ptr, n)
}

// version returns the release of SQLite in the module.
func (mod *module) version(ctx context.Context) (string, error) {
	ptr, err := mod.call(ctx, fnLibversion)
	if err != nil {
		return "", err
	}
	return mod.cstring(ctx, ptr)
}
