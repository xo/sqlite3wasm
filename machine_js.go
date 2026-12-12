//go:build js

package sqlite3wasm

import (
	"context"
	"fmt"
	"sync"
	"syscall/js"
)

// This file runs the module in the WebAssembly engine of the browser, next to
// the Go program, and not inside it. Go reaches the module through
// syscall/js, and the two have separate memories, so every byte that crosses
// is copied (D2, D3).
//
// The module is not in the Go program. The first open fetches it from the
// URL that SetModuleURL sets, checks its SHA-256 and compiles it with
// WebAssembly.compile (D10). The three functions that the module imports are
// built into JavaScript, so no Go code runs while SQLite runs.

// engine holds the compiled module, which every machine instantiates. A
// fetch that fails is not kept, so the next open tries again.
var engine struct {
	mu     sync.Mutex
	module js.Value
}

// machine is one instance of the module. It is not safe for concurrent use,
// and module holds the lock that makes it safe.
type machine struct {
	mem js.Value
	fns [fnCount]js.Value
	u8  js.Value
}

// newMachine instantiates the module. The browser runs one goroutine at a
// time, so nothing can cancel a statement while it runs, and interrupted is
// not used. Do not call this from a function that JavaScript calls, such as
// an event handler, because it waits for a promise, and a promise cannot
// settle until that function returns.
func newMachine(ctx context.Context, _ func(id int32) bool) (*machine, error) {
	compiled, err := compiledModule(ctx)
	if err != nil {
		return nil, err
	}
	global := js.Global()
	env := global.Get("Object").New()
	env.Set("xo_now", global.Get("Date").Get("now"))
	env.Set("xo_random", global.Get("Math").Get("random"))
	// Function.prototype returns undefined, which is 0 to the module.
	env.Set("xo_interrupted", global.Get("Function").Get("prototype"))
	imports := global.Get("Object").New()
	imports.Set("env", env)
	inst, err := await(ctx, global.Get("WebAssembly").Call("instantiate", compiled, imports))
	if err != nil {
		return nil, fmt.Errorf("instantiating the module: %w", err)
	}
	exports := inst.Get("exports")
	m := &machine{mem: exports.Get("memory")}
	for i, name := range fnNames {
		if m.fns[i] = exports.Get(name); m.fns[i].Type() != js.TypeFunction {
			return nil, fmt.Errorf("finding the export %s: %w", name, ErrModule)
		}
	}
	if init := exports.Get("_initialize"); init.Type() == js.TypeFunction {
		init.Invoke()
	}
	return m, nil
}

// moduleLocation returns the URL of the module.
func moduleLocation() string {
	moduleURL.mu.Lock()
	defer moduleURL.mu.Unlock()
	if moduleURL.url == "" {
		return "sqlite3.wasm"
	}
	return moduleURL.url
}

// compiledModule returns the compiled module, and fetches, checks and
// compiles it at the first call that succeeds.
func compiledModule(ctx context.Context) (js.Value, error) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if !engine.module.IsUndefined() {
		return engine.module, nil
	}
	url := moduleLocation()
	global := js.Global()
	resp, err := await(ctx, global.Call("fetch", url))
	if err != nil {
		return js.Undefined(), fmt.Errorf("fetching the module from %s: %w: %w", url, ErrFetch, err)
	}
	if !resp.Get("ok").Bool() {
		return js.Undefined(), fmt.Errorf("fetching the module from %s: status %d: %w", url, resp.Get("status").Int(), ErrFetch)
	}
	buf, err := await(ctx, resp.Call("arrayBuffer"))
	if err != nil {
		return js.Undefined(), fmt.Errorf("reading the module from %s: %w: %w", url, ErrFetch, err)
	}
	src := global.Get("Uint8Array").New(buf)
	b := make([]byte, src.Get("length").Int())
	js.CopyBytesToGo(b, src)
	if err := checkModule(b); err != nil {
		return js.Undefined(), fmt.Errorf("checking the module from %s: %w", url, err)
	}
	compiled, err := await(ctx, global.Get("WebAssembly").Call("compile", src))
	if err != nil {
		return js.Undefined(), fmt.Errorf("compiling the module from %s: %w", url, err)
	}
	engine.module = compiled
	return compiled, nil
}

// await waits for a promise to settle and returns its value.
func await(ctx context.Context, p js.Value) (js.Value, error) {
	type result struct {
		v   js.Value
		err error
	}
	ch := make(chan result, 1)
	ok := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ch <- result{v: args[0]}
		return nil
	})
	defer ok.Release()
	fail := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ch <- result{err: js.Error{Value: args[0]}}
		return nil
	})
	defer fail.Release()
	p.Call("then", ok, fail)
	select {
	case r := <-ch:
		return r.v, r.err
	case <-ctx.Done():
		return js.Undefined(), ctx.Err()
	}
}

// call calls an export. Every export takes and returns 32 bit integers. A
// trap in the module is a JavaScript exception, which syscall/js raises as a
// panic, and call returns it as an error.
func (m *machine) call(_ context.Context, f fn, args ...uint32) (r uint32, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("calling %s: %v: %w", fnNames[f], p, ErrModule)
		}
	}()
	vals := make([]any, len(args))
	for i, a := range args {
		vals[i] = int32(a)
	}
	v := m.fns[f].Invoke(vals...)
	if v.Type() != js.TypeNumber {
		return 0, nil
	}
	return uint32(v.Int()), nil
}

// view returns a byte view of the memory of the module. A call that grows the
// memory detaches the old buffer, so the view is made again when that
// happened.
func (m *machine) view() js.Value {
	if m.u8.IsUndefined() || m.u8.Get("byteLength").Int() == 0 {
		m.u8 = js.Global().Get("Uint8Array").New(m.mem.Get("buffer"))
	}
	return m.u8
}

// read copies n bytes from the memory of the module.
func (m *machine) read(ptr, n uint32) []byte {
	b := make([]byte, n)
	if n > 0 {
		js.CopyBytesToGo(b, m.view().Call("subarray", ptr, ptr+n))
	}
	return b
}

// write copies b into the memory of the module.
func (m *machine) write(ptr uint32, b []byte) {
	if len(b) > 0 {
		js.CopyBytesToJS(m.view().Call("subarray", ptr, ptr+uint32(len(b))), b)
	}
}

// close drops the instance. The garbage collector of the browser frees it.
func (m *machine) close(context.Context) error {
	m.mem, m.u8 = js.Undefined(), js.Undefined()
	return nil
}
