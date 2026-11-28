package sqlite3wasm

import (
	"fmt"
	"net/url"
	"strings"
)

// memoryName is the name of a private database in memory.
const memoryName = ":memory:"

// Config is a parsed data source name.
type Config struct {
	// Name names the database. An empty name and ":memory:" are a private
	// database of one connection. Any other name is a memdb database that
	// every connection of one connector shares. The name starts with a
	// slash, which is what makes memdb share it.
	Name string
	// Pragmas are run on every new connection, in order, each as
	// "PRAGMA " followed by the text, such as foreign_keys(0).
	Pragmas []string
}

// memory reports whether the database is private to its connection.
func (cfg Config) memory() bool {
	return cfg.Name == "" || cfg.Name == memoryName
}

// filename returns the name that sqlite3_open_v2 takes.
func (cfg Config) filename() string {
	if cfg.memory() {
		return memoryName
	}
	return "file:" + escapePath(cfg.Name) + "?vfs=memdb"
}

// ParseDSN parses a data source name. It has the form
//
//	[sqlite3wasm:]name[?pragma=text&...]
//
// The scheme is optional, because dburl passes the name without it. A name
// that is not empty or ":memory:" gets a slash in front if it has none. The
// one key is pragma, which can repeat. Any other key is an error, so that a
// spelling mistake is not ignored.
func ParseDSN(dsn string) (Config, error) {
	s := strings.TrimPrefix(dsn, Name+":")
	name, query, _ := strings.Cut(s, "?")
	name, err := url.PathUnescape(name)
	if err != nil {
		return Config{}, fmt.Errorf("parsing the name of %q: %w", dsn, err)
	}
	cfg := Config{Name: normalizeName(name)}
	values, err := url.ParseQuery(query)
	if err != nil {
		return Config{}, fmt.Errorf("parsing the query of %q: %w", dsn, err)
	}
	for k, v := range values {
		if k != "pragma" {
			return Config{}, fmt.Errorf("parsing %q: the key %q: %w", dsn, k, ErrUnknownKey)
		}
		cfg.Pragmas = v
	}
	return cfg, nil
}

// normalizeName returns the name of a database as Config holds it. A name
// that is not empty or ":memory:" gets one slash in front.
func normalizeName(name string) string {
	if name == "" || name == memoryName {
		return name
	}
	return "/" + strings.TrimLeft(name, "/")
}

// FormatDSN returns the data source name of cfg, with the scheme. ParseDSN
// reads it back to the same Config.
func FormatDSN(cfg Config) string {
	var b strings.Builder
	b.WriteString(Name + ":")
	b.WriteString(escapePath(cfg.Name))
	for i, p := range cfg.Pragmas {
		if i == 0 {
			b.WriteByte('?')
		} else {
			b.WriteByte('&')
		}
		b.WriteString("pragma=" + url.QueryEscape(p))
	}
	return b.String()
}

// escapePath escapes a name for a URL path, and keeps each slash.
func escapePath(name string) string {
	return (&url.URL{Path: name}).EscapedPath()
}
