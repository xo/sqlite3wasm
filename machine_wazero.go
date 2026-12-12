//go:build !js

package sqlite3wasm

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/binary"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// This file runs the module under wazero, which is how the package works on
// every target that is not a browser. That build exists for the tests, so
// that go test ./... runs the same module on any computer (D2).

// wasmModule is SQLite and wasm/xo.c, built by wasm/build.sh with zig. Only
// this build embeds it. A browser build fetches it (D10).
//
//go:embed wasm/sqlite3.wasm
var wasmModule []byte

// engine is the wazero state that every machine shares. The module is
// checked and compiled once for each process, and each machine instantiates
// it in a runtime of its own, which reads the compiled code from the shared
// cache.
var engine struct {
	once  sync.Once
	cache wazero.CompilationCache
	err   error
}

// machine is one instance of the module. It is not safe for concurrent use,
// and module holds the lock that makes it safe.
type machine struct {
	rt    wazero.Runtime
	mod   api.Module
	mem   api.Memory
	fns   [fnCount]api.Function
	stack []uint64
}

// newMachine instantiates the module. interrupted reports whether the
// statement that a connection runs is canceled, and the module calls it while
// a statement runs.
func newMachine(ctx context.Context, interrupted func(id int32) bool) (*machine, error) {
	engine.once.Do(func() {
		engine.cache = wazero.NewCompilationCache()
		engine.err = checkModule(wasmModule)
	})
	if engine.err != nil {
		return nil, fmt.Errorf("checking the embedded module: %w", engine.err)
	}
	cfg := wazero.NewRuntimeConfig().
		WithCompilationCache(engine.cache).
		WithCoreFeatures(api.CoreFeaturesV2)
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	_, err := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().
		WithGoFunction(api.GoFunc(func(_ context.Context, stack []uint64) {
			stack[0] = api.EncodeF64(float64(time.Now().UnixMilli()))
		}), nil, []api.ValueType{api.ValueTypeF64}).
		Export("xo_now").
		NewFunctionBuilder().
		WithGoFunction(api.GoFunc(func(_ context.Context, stack []uint64) {
			var b [8]byte
			_, _ = rand.Read(b[:])
			stack[0] = api.EncodeF64(float64(binary.LittleEndian.Uint64(b[:])>>11) / (1 << 53))
		}), nil, []api.ValueType{api.ValueTypeF64}).
		Export("xo_random").
		NewFunctionBuilder().
		WithGoFunction(api.GoFunc(func(_ context.Context, stack []uint64) {
			var v uint64
			if interrupted(api.DecodeI32(stack[0])) {
				v = 1
			}
			stack[0] = v
		}), []api.ValueType{api.ValueTypeI32}, []api.ValueType{api.ValueTypeI32}).
		Export("xo_interrupted").
		Instantiate(ctx)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("instantiating the host functions: %w", err)
	}
	compiled, err := rt.CompileModule(ctx, wasmModule)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("compiling the module: %w", err)
	}
	mod, err := rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithName("sqlite3"))
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("instantiating the module: %w", err)
	}
	m := &machine{rt: rt, mod: mod, mem: mod.Memory(), stack: make([]uint64, 8)}
	for i, name := range fnNames {
		if m.fns[i] = mod.ExportedFunction(name); m.fns[i] == nil {
			_ = rt.Close(ctx)
			return nil, fmt.Errorf("finding the export %s: %w", name, ErrModule)
		}
	}
	if init := mod.ExportedFunction("_initialize"); init != nil {
		if _, err := init.Call(ctx); err != nil {
			_ = rt.Close(ctx)
			return nil, fmt.Errorf("initializing the module: %w", err)
		}
	}
	return m, nil
}

// call calls an export. Every export takes and returns 32 bit integers.
func (m *machine) call(ctx context.Context, f fn, args ...uint32) (uint32, error) {
	for i, a := range args {
		m.stack[i] = uint64(a)
	}
	if err := m.fns[f].CallWithStack(ctx, m.stack); err != nil {
		return 0, fmt.Errorf("calling %s: %w", fnNames[f], err)
	}
	return uint32(m.stack[0]), nil
}

// read copies n bytes from the memory of the module.
func (m *machine) read(ptr, n uint32) []byte {
	b, ok := m.mem.Read(ptr, n)
	if !ok {
		panic(fmt.Sprintf("sqlite3wasm: reading %d bytes at %#x is outside the memory of the module", n, ptr))
	}
	return append([]byte(nil), b...)
}

// write copies b into the memory of the module.
func (m *machine) write(ptr uint32, b []byte) {
	if len(b) > math.MaxUint32 || !m.mem.Write(ptr, b) {
		panic(fmt.Sprintf("sqlite3wasm: writing %d bytes at %#x is outside the memory of the module", len(b), ptr))
	}
}

// close frees the instance and its memory.
func (m *machine) close(ctx context.Context) error {
	return m.rt.Close(ctx)
}
