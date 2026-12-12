package sqlite3wasm

import (
	"errors"
	"testing"
)

func TestCheckModuleRefusesOtherBytes(t *testing.T) {
	t.Parallel()
	if err := checkModule([]byte("not the module")); !errors.Is(err, ErrChecksum) {
		t.Fatalf("expected ErrChecksum, got %v", err)
	}
}
