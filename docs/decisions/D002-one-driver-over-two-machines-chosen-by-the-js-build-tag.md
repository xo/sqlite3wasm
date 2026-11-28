# D2. One driver over two machines chosen by the js build tag

Status: Proposed.

The driver code is one set of files for every target. It calls the module
through a type called `machine`, which has four methods: `call`, `read`,
`write` and `close`. Two files define it. `machine_wazero.go` has the build
constraint `!js` and uses wazero. `machine_js.go` has `js` and uses
`syscall/js`. No other file has a build constraint.

Every export that the Go side calls takes and returns 32 bit integers. A 64
bit integer crosses through the memory of the module, because a JavaScript
host cannot pass one to a WebAssembly function as a plain number.

## Reason

The two machines differ in how they reach the module and nothing else. A
build constraint on two small files keeps every statement on one code path,
so the tests of the root package test both.

The other `xo` repositories forbid a build constraint on an operating system.
They allow a driver its own platform builds, and this is that case. The
constraint selects the machine and nothing else.

## Rejected

- An interface with an implementation for each target. A type with the same
  methods in two files costs nothing at run time and needs no interface.
- `//go:wasmimport` from the Go program to the exports of the module. The Go
  toolchain supports it for `wasip1`, and a `js` program cannot bind it to
  another instance at run time. The two instances also have separate
  memories, so a pointer still cannot cross.
