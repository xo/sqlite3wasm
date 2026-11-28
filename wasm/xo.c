// xo.c is the small C layer that sqlite3wasm adds to the SQLite amalgamation.
//
// It does three things. It registers the one operating system layer that the
// module has, which keeps every database in memory. It moves a whole row, or
// every argument of a statement, through one buffer, so that the Go side makes
// one call and one copy for each and not one for each value. It passes every
// 64 bit integer through memory, because a JavaScript host cannot pass one to
// a WebAssembly function as a plain number. See docs/WASM.md.

#include <stdint.h>
#include <string.h>

#include "sqlite3.h"

#define XO_EXPORT(name) __attribute__((export_name(#name)))
#define XO_IMPORT(name) __attribute__((import_module("env"), import_name(#name)))

// The host supplies these three functions. Every one of them has a form in
// plain JavaScript that needs no Go code, which is why they return a double
// and take no pointer: Date.now, Math.random and Function.prototype.
XO_IMPORT(xo_now) double xo_now(void);
XO_IMPORT(xo_random) double xo_random(void);
XO_IMPORT(xo_interrupted) int xo_interrupted(int id);

// The operating system layer. Nothing reaches a file. A main database is
// either ":memory:" or a memdb database, and SQLITE_TEMP_STORE=3 keeps every
// temporary file in memory too. The layer supplies time and randomness, which
// the memdb layer borrows from it.

static int xoOpen(sqlite3_vfs *vfs, sqlite3_filename name, sqlite3_file *file, int flags, int *outFlags) {
	(void)vfs;
	(void)name;
	(void)flags;
	(void)outFlags;
	file->pMethods = 0;
	return SQLITE_CANTOPEN;
}

static int xoDelete(sqlite3_vfs *vfs, const char *name, int sync) {
	(void)vfs;
	(void)name;
	(void)sync;
	return SQLITE_OK;
}

static int xoAccess(sqlite3_vfs *vfs, const char *name, int flags, int *out) {
	(void)vfs;
	(void)name;
	(void)flags;
	*out = 0;
	return SQLITE_OK;
}

static int xoFullPathname(sqlite3_vfs *vfs, const char *name, int n, char *out) {
	(void)vfs;
	sqlite3_snprintf(n, out, "%s", name);
	return SQLITE_OK;
}

static int xoRandomness(sqlite3_vfs *vfs, int n, char *out) {
	(void)vfs;
	for (int i = 0; i < n; i++) {
		out[i] = (char)(xo_random() * 256.0);
	}
	return n;
}

static int xoSleep(sqlite3_vfs *vfs, int micro) {
	(void)vfs;
	return micro;
}

// The Julian day number of the Unix epoch, in milliseconds.
#define XO_UNIX_EPOCH_MS 210866760000000LL

static int xoCurrentTimeInt64(sqlite3_vfs *vfs, sqlite3_int64 *out) {
	(void)vfs;
	*out = XO_UNIX_EPOCH_MS + (sqlite3_int64)xo_now();
	return SQLITE_OK;
}

static int xoCurrentTime(sqlite3_vfs *vfs, double *out) {
	sqlite3_int64 ms;
	xoCurrentTimeInt64(vfs, &ms);
	*out = (double)ms / 86400000.0;
	return SQLITE_OK;
}

static int xoGetLastError(sqlite3_vfs *vfs, int n, char *out) {
	(void)vfs;
	(void)n;
	(void)out;
	return 0;
}

static sqlite3_vfs xoVFS = {
	.iVersion = 2,
	.szOsFile = sizeof(sqlite3_file),
	.mxPathname = 512,
	.zName = "xo",
	.xOpen = xoOpen,
	.xDelete = xoDelete,
	.xAccess = xoAccess,
	.xFullPathname = xoFullPathname,
	.xRandomness = xoRandomness,
	.xSleep = xoSleep,
	.xCurrentTime = xoCurrentTime,
	.xGetLastError = xoGetLastError,
	.xCurrentTimeInt64 = xoCurrentTimeInt64,
};

int sqlite3_os_init(void) {
	return sqlite3_vfs_register(&xoVFS, 1);
}

int sqlite3_os_end(void) {
	return SQLITE_OK;
}

// A growable buffer that the module owns. One serves rows and one serves
// column names, and the Go side reads each one after the call that fills it.

typedef struct {
	uint8_t *p;
	uint32_t n;
	uint32_t cap;
} xoBuf;

static xoBuf rowBuf;
static xoBuf colBuf;

static int xoReserve(xoBuf *b, uint32_t n) {
	if (b->n + n <= b->cap) {
		return SQLITE_OK;
	}
	uint32_t cap = b->cap ? b->cap : 1024;
	while (cap < b->n + n) {
		cap *= 2;
	}
	uint8_t *p = sqlite3_realloc(b->p, (int)cap);
	if (!p) {
		return SQLITE_NOMEM;
	}
	b->p = p;
	b->cap = cap;
	return SQLITE_OK;
}

static int xoPut(xoBuf *b, const void *v, uint32_t n) {
	int rc = xoReserve(b, n);
	if (rc != SQLITE_OK) {
		return rc;
	}
	if (n) {
		memcpy(b->p + b->n, v, n);
	}
	b->n += n;
	return SQLITE_OK;
}

static int xoPutU8(xoBuf *b, uint8_t v) {
	return xoPut(b, &v, 1);
}

static int xoPutU32(xoBuf *b, uint32_t v) {
	return xoPut(b, &v, 4);
}

static int xoPutText(xoBuf *b, const char *s) {
	if (!s) {
		return xoPutU32(b, 0xffffffff);
	}
	uint32_t n = (uint32_t)strlen(s);
	int rc = xoPutU32(b, n);
	if (rc != SQLITE_OK) {
		return rc;
	}
	return xoPut(b, s, n);
}

// The result of a call that fills a buffer. The Go side allocates one of
// these for each connection and passes its address.
typedef struct {
	uint32_t ptr;
	uint32_t len;
} xoOut;

static void xoSet(xoOut *out, xoBuf *b) {
	out->ptr = (uint32_t)(uintptr_t)b->p;
	out->len = b->n;
}

// xo_step steps a statement. On SQLITE_ROW it encodes the row and points out
// at it. A value is a type byte from SQLITE_INTEGER to SQLITE_NULL followed by
// eight bytes for an integer or a float, or a length of four bytes and the
// bytes for text or a blob. Every number is little endian.
XO_EXPORT(xo_step)
int xo_step(sqlite3_stmt *stmt, xoOut *out) {
	int rc = sqlite3_step(stmt);
	if (rc != SQLITE_ROW) {
		return rc;
	}
	rowBuf.n = 0;
	int n = sqlite3_column_count(stmt);
	for (int i = 0; i < n; i++) {
		int typ = sqlite3_column_type(stmt, i);
		int err = xoPutU8(&rowBuf, (uint8_t)typ);
		switch (typ) {
		case SQLITE_INTEGER: {
			sqlite3_int64 v = sqlite3_column_int64(stmt, i);
			err = err ? err : xoPut(&rowBuf, &v, 8);
			break;
		}
		case SQLITE_FLOAT: {
			double v = sqlite3_column_double(stmt, i);
			err = err ? err : xoPut(&rowBuf, &v, 8);
			break;
		}
		case SQLITE_TEXT: {
			const unsigned char *v = sqlite3_column_text(stmt, i);
			uint32_t l = (uint32_t)sqlite3_column_bytes(stmt, i);
			err = err ? err : xoPutU32(&rowBuf, l);
			err = err ? err : xoPut(&rowBuf, v, l);
			break;
		}
		case SQLITE_BLOB: {
			const void *v = sqlite3_column_blob(stmt, i);
			uint32_t l = (uint32_t)sqlite3_column_bytes(stmt, i);
			err = err ? err : xoPutU32(&rowBuf, l);
			err = err ? err : xoPut(&rowBuf, v, l);
			break;
		}
		}
		if (err != SQLITE_OK) {
			return err;
		}
	}
	xoSet(out, &rowBuf);
	return rc;
}

// xo_columns encodes the name and the declared type of every column of a
// statement, as text values with a length of four bytes. A length of
// 0xffffffff is a NULL, which an expression column has for its type.
XO_EXPORT(xo_columns)
int xo_columns(sqlite3_stmt *stmt, xoOut *out) {
	colBuf.n = 0;
	int n = sqlite3_column_count(stmt);
	for (int i = 0; i < n; i++) {
		int rc = xoPutText(&colBuf, sqlite3_column_name(stmt, i));
		if (rc == SQLITE_OK) {
			rc = xoPutText(&colBuf, sqlite3_column_decltype(stmt, i));
		}
		if (rc != SQLITE_OK) {
			return rc;
		}
	}
	xoSet(out, &colBuf);
	return SQLITE_OK;
}

// xo_bind binds every argument of a statement from one buffer, which uses the
// same encoding as a row. The first argument is index 1. SQLite copies every
// value, so the caller can free the buffer when the call returns.
XO_EXPORT(xo_bind)
int xo_bind(sqlite3_stmt *stmt, const uint8_t *p, uint32_t len) {
	const uint8_t *end = p + len;
	int i = 1;
	int rc = SQLITE_OK;
	while (p < end && rc == SQLITE_OK) {
		uint8_t typ = *p++;
		switch (typ) {
		case SQLITE_INTEGER: {
			sqlite3_int64 v;
			memcpy(&v, p, 8);
			p += 8;
			rc = sqlite3_bind_int64(stmt, i, v);
			break;
		}
		case SQLITE_FLOAT: {
			double v;
			memcpy(&v, p, 8);
			p += 8;
			rc = sqlite3_bind_double(stmt, i, v);
			break;
		}
		case SQLITE_TEXT: {
			uint32_t l;
			memcpy(&l, p, 4);
			p += 4;
			rc = sqlite3_bind_text(stmt, i, (const char *)p, (int)l, SQLITE_TRANSIENT);
			p += l;
			break;
		}
		case SQLITE_BLOB: {
			uint32_t l;
			memcpy(&l, p, 4);
			p += 4;
			rc = sqlite3_bind_blob(stmt, i, p, (int)l, SQLITE_TRANSIENT);
			p += l;
			break;
		}
		case SQLITE_NULL:
			rc = sqlite3_bind_null(stmt, i);
			break;
		default:
			return SQLITE_MISUSE;
		}
		i++;
	}
	return rc;
}

// xo_result writes the last inserted row id and the count of changed rows
// as two 64 bit integers.
XO_EXPORT(xo_result)
void xo_result(sqlite3 *db, sqlite3_int64 *out) {
	out[0] = sqlite3_last_insert_rowid(db);
	out[1] = sqlite3_changes64(db);
}

// xoWatch is what the progress handler of a connection reads. The Go side
// allocates one for each connection and writes deadline before each
// statement, as milliseconds since the Unix epoch, or 0 for none.
typedef struct {
	int32_t id;
	int32_t pad;
	int64_t deadline;
} xoWatch;

static int xoProgress(void *arg) {
	xoWatch *w = arg;
	if (xo_interrupted(w->id)) {
		return 1;
	}
	return w->deadline != 0 && (int64_t)xo_now() >= w->deadline;
}

// xo_watch makes SQLite stop a statement of db when its deadline passes or
// when the host says that it is canceled. SQLite asks every few thousand
// instructions. The deadline works in a browser too, where nothing else can
// run while SQLite runs.
XO_EXPORT(xo_watch)
void xo_watch(sqlite3 *db, xoWatch *w) {
	sqlite3_progress_handler(db, 4096, xoProgress, w);
}

// xo_deserialize replaces schema of db with a copy of the n bytes at p. The
// database stays in memory, can grow, and is freed with the connection.
XO_EXPORT(xo_deserialize)
int xo_deserialize(sqlite3 *db, const char *schema, const uint8_t *p, uint32_t n) {
	uint8_t *buf = sqlite3_malloc64(n);
	if (!buf) {
		return SQLITE_NOMEM;
	}
	memcpy(buf, p, n);
	return sqlite3_deserialize(db, schema, buf, n, n, SQLITE_DESERIALIZE_FREEONCLOSE | SQLITE_DESERIALIZE_RESIZEABLE);
}

// xo_load copies the n bytes at p, which are the content of a database file,
// into schema of db. It works on a memdb database that other connections
// share, which sqlite3_deserialize does not, because that gives the
// connection a private copy. It deserializes into a private database and
// copies that into schema with the backup interface.
XO_EXPORT(xo_load)
int xo_load(sqlite3 *db, const char *schema, const uint8_t *p, uint32_t n) {
	sqlite3 *tmp = 0;
	int rc = sqlite3_open_v2(":memory:", &tmp, SQLITE_OPEN_READWRITE | SQLITE_OPEN_MEMORY, 0);
	if (rc == SQLITE_OK) {
		rc = xo_deserialize(tmp, "main", p, n);
	}
	if (rc == SQLITE_OK) {
		sqlite3_backup *b = sqlite3_backup_init(db, schema, tmp, "main");
		if (!b) {
			rc = sqlite3_extended_errcode(db);
		} else {
			sqlite3_backup_step(b, -1);
			rc = sqlite3_backup_finish(b);
		}
	}
	sqlite3_close_v2(tmp);
	return rc;
}

// xo_serialize copies schema of db into memory that the caller frees with
// sqlite3_free, and points out at it.
XO_EXPORT(xo_serialize)
int xo_serialize(sqlite3 *db, const char *schema, xoOut *out) {
	sqlite3_int64 n = 0;
	unsigned char *p = sqlite3_serialize(db, schema, &n, 0);
	if (!p) {
		return n == 0 ? SQLITE_OK : SQLITE_NOMEM;
	}
	out->ptr = (uint32_t)(uintptr_t)p;
	out->len = (uint32_t)n;
	return SQLITE_OK;
}
