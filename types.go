package sqlite3wasm

import (
	"database/sql/driver"
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"
)

// The fundamental types of SQLite, which are also the type bytes of the
// encoding that xo.c uses for a row and for the arguments of a statement.
const (
	typeInteger = 1
	typeFloat   = 2
	typeText    = 3
	typeBlob    = 4
	typeNull    = 5
)

// TimeFormat is the format of a time.Time that the driver binds. It is the
// format that mattn/go-sqlite3 writes, so that a database file reads the same
// with either driver.
const TimeFormat = "2006-01-02 15:04:05.999999999-07:00"

// timeFormats are the formats that the driver reads from a column whose
// declared type is DATE, DATETIME or TIMESTAMP, in the order it tries them.
var timeFormats = []string{
	TimeFormat,
	"2006-01-02T15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04",
	"2006-01-02T15:04",
	"2006-01-02",
}

// checkValue takes the types that encodeArgs binds as they are.
func checkValue(nv *driver.NamedValue) error {
	switch nv.Value.(type) {
	case nil, int64, float64, bool, string, []byte, time.Time:
		return nil
	}
	return driver.ErrSkip
}

// encodeArgs encodes the arguments of a statement for xo_bind. A bool is an
// integer, a time.Time is text in TimeFormat, and a nil []byte is NULL.
func encodeArgs(args []driver.NamedValue) ([]byte, error) {
	var b []byte
	for _, a := range args {
		if a.Name != "" {
			return nil, ErrNamed
		}
		switch v := a.Value.(type) {
		case nil:
			b = append(b, typeNull)
		case int64:
			b = append(b, typeInteger)
			b = binary.LittleEndian.AppendUint64(b, uint64(v))
		case bool:
			var n uint64
			if v {
				n = 1
			}
			b = append(b, typeInteger)
			b = binary.LittleEndian.AppendUint64(b, n)
		case float64:
			b = append(b, typeFloat)
			b = binary.LittleEndian.AppendUint64(b, math.Float64bits(v))
		case string:
			b = appendBytes(b, typeText, []byte(v))
		case []byte:
			if v == nil {
				b = append(b, typeNull)
				break
			}
			b = appendBytes(b, typeBlob, v)
		case time.Time:
			b = appendBytes(b, typeText, []byte(v.Format(TimeFormat)))
		default:
			return nil, fmt.Errorf("binding argument %d of type %T: %w", a.Ordinal, v, ErrArgumentType)
		}
	}
	return b, nil
}

// appendBytes appends a type byte, a length and the bytes.
func appendBytes(b []byte, typ byte, v []byte) []byte {
	b = append(b, typ)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(v)))
	return append(b, v...)
}

// column is a column of a result.
type column struct {
	name     string
	decl     string
	declNull bool
	kind     kind
}

// kind is how the driver reads a value of a column, which comes from its
// declared type.
type kind int

// The kinds.
const (
	kindAny kind = iota
	kindInteger
	kindFloat
	kindText
	kindBlob
	kindBool
	kindTime
)

// typeName returns the declared type in upper case.
func (c column) typeName() string {
	return strings.ToUpper(c.decl)
}

// scanType returns the Go type of a value that is not NULL.
func (c column) scanType() reflect.Type {
	switch c.kind {
	case kindInteger:
		return reflect.TypeFor[int64]()
	case kindFloat:
		return reflect.TypeFor[float64]()
	case kindText:
		return reflect.TypeFor[string]()
	case kindBlob:
		return reflect.TypeFor[[]byte]()
	case kindBool:
		return reflect.TypeFor[bool]()
	case kindTime:
		return reflect.TypeFor[time.Time]()
	}
	return reflect.TypeFor[any]()
}

// kindOf returns the kind of a declared type. It follows the rules of type
// affinity in https://sqlite.org/datatype3.html, and reads BOOLEAN, DATE,
// DATETIME and TIMESTAMP the way mattn/go-sqlite3 does.
func kindOf(decl string, null bool) kind {
	if null {
		return kindAny
	}
	d := strings.ToUpper(decl)
	if i := strings.IndexByte(d, '('); i >= 0 {
		d = d[:i]
	}
	d = strings.TrimSpace(d)
	switch d {
	case "BOOLEAN", "BOOL":
		return kindBool
	case "DATE", "DATETIME", "TIMESTAMP":
		return kindTime
	}
	switch {
	case strings.Contains(d, "INT"):
		return kindInteger
	case strings.Contains(d, "CHAR"), strings.Contains(d, "CLOB"), strings.Contains(d, "TEXT"):
		return kindText
	case d == "", strings.Contains(d, "BLOB"):
		return kindBlob
	case strings.Contains(d, "REAL"), strings.Contains(d, "FLOA"), strings.Contains(d, "DOUB"):
		return kindFloat
	}
	return kindAny
}

// decodeColumns decodes the buffer of xo_columns.
func decodeColumns(b []byte) ([]column, error) {
	var cols []column
	for len(b) > 0 {
		var c column
		var ok bool
		if c.name, _, b, ok = readText(b); !ok {
			return nil, fmt.Errorf("reading the name of column %d: %w", len(cols), ErrModule)
		}
		if c.decl, c.declNull, b, ok = readText(b); !ok {
			return nil, fmt.Errorf("reading the type of column %d: %w", len(cols), ErrModule)
		}
		c.kind = kindOf(c.decl, c.declNull)
		cols = append(cols, c)
	}
	return cols, nil
}

// readText reads a length of four bytes and the text, where 0xffffffff is
// NULL.
func readText(b []byte) (string, bool, []byte, bool) {
	if len(b) < 4 {
		return "", false, nil, false
	}
	n := binary.LittleEndian.Uint32(b)
	b = b[4:]
	if n == math.MaxUint32 {
		return "", true, b, true
	}
	if uint64(len(b)) < uint64(n) {
		return "", false, nil, false
	}
	return string(b[:n]), false, b[n:], true
}

// decodeRow decodes the buffer of xo_step into dest. A NULL is nil, never a
// zero value.
func decodeRow(b []byte, cols []column, dest []driver.Value) error {
	for i := range dest {
		if len(b) == 0 {
			return fmt.Errorf("reading column %d: the row is short: %w", i, ErrModule)
		}
		typ := b[0]
		b = b[1:]
		switch typ {
		case typeNull:
			dest[i] = nil
		case typeInteger, typeFloat:
			if len(b) < 8 {
				return fmt.Errorf("reading column %d: the row is short: %w", i, ErrModule)
			}
			u := binary.LittleEndian.Uint64(b)
			b = b[8:]
			if typ == typeFloat {
				dest[i] = math.Float64frombits(u)
				break
			}
			if cols[i].kind == kindBool {
				dest[i] = u != 0
				break
			}
			dest[i] = int64(u)
		case typeText, typeBlob:
			if len(b) < 4 {
				return fmt.Errorf("reading column %d: the row is short: %w", i, ErrModule)
			}
			n := binary.LittleEndian.Uint32(b)
			b = b[4:]
			if uint64(len(b)) < uint64(n) {
				return fmt.Errorf("reading column %d: the row is short: %w", i, ErrModule)
			}
			v := b[:n:n]
			b = b[n:]
			if typ == typeBlob {
				dest[i] = v
				break
			}
			dest[i] = textValue(string(v), cols[i].kind)
		default:
			return fmt.Errorf("reading column %d: the type byte %d: %w", i, typ, ErrModule)
		}
	}
	return nil
}

// textValue returns text as a time.Time if its column is a time and the text
// parses, and as a string if not.
func textValue(s string, k kind) driver.Value {
	if k != kindTime {
		return s
	}
	t := strings.TrimSuffix(s, "Z")
	for _, f := range timeFormats {
		if v, err := time.ParseInLocation(f, t, time.UTC); err == nil {
			return v
		}
	}
	return s
}
