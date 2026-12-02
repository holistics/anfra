// Package sdkscript runs the SDK's scripts: the entries @holistics/anfra-sdk ships for a host to
// run, such as declaration.js, which the host provides. It runs them in QuickJS-NG compiled to
// WebAssembly, inside this process, through wazero, with nothing but a clock: no filesystem,
// network, arguments or environment. See docs/designs/app-declaration.md.
//
// A script is compiled once (Compile), and each run starts an instance of its own (Start), which
// evaluates the script, then runs what the caller gives it.
package sdkscript

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"

	quickjs "github.com/aperturerobotics/go-quickjs-wasi-reactor"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

const (
	// MemoryLimit bounds what QuickJS allocates for an instance.
	MemoryLimit = 128 << 20
	// memoryPages bounds the instance's whole memory, QuickJS's own data and stack with it, in wasm
	// pages of 64 KiB: a backstop to MemoryLimit.
	memoryPages = 4096
)

// ThrownGlobal is where RunScript leaves a script's uncaught exception, for the SDK's script to read.
const ThrownGlobal = "__anfraThrown"

// QuickJS's JS_Eval flags, a JSValue's exception tag, a promise's rejected state, and a size_t.
const (
	evalGlobal      = 0
	evalModule      = 1
	evalCompileOnly = 1 << 5
	objectBytecode  = 1 // JS_WRITE_OBJ_BYTECODE and JS_READ_OBJ_BYTECODE
	exceptionTag    = 6
	promiseRejected = 2
	sizeBytes       = 4
)

// engine is QuickJS compiled once per process. It doesn't depend on any script, so every one
// shares it; each instance instantiates it afresh.
type engine struct {
	runtime wazero.Runtime
	module  wazero.CompiledModule
}

var loadEngine = sync.OnceValues(func() (*engine, error) {
	ctx := context.Background()
	runtime := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithMemoryLimitPages(memoryPages).
		WithCloseOnContextDone(true))
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, runtime); err != nil {
		return nil, fmt.Errorf("set up WASI: %w", err)
	}
	module, err := runtime.CompileModule(ctx, quickjs.QuickJSWASM)
	if err != nil {
		return nil, fmt.Errorf("compile QuickJS: %w", err)
	}
	return &engine{runtime: runtime, module: module}, nil
})

// Compiled is an SDK script as QuickJS bytecode, which any number of instances start from.
type Compiled struct {
	engine   *engine
	file     string
	bytecode []byte
}

// Compile compiles source, an SDK script, in an instance of its own, and QuickJS, once for the
// process. file is the name the script runs as, in an error's stack, and so does the caller's own
// code run in its instances. Bytecode is only ever read back by the same QuickJS build, and only
// ours: QuickJS doesn't verify it.
func Compile(ctx context.Context, source []byte, file string) (*Compiled, error) {
	e, err := loadEngine()
	if err != nil {
		return nil, err
	}
	v, err := e.instantiate(ctx, file)
	if err != nil {
		return nil, err
	}
	defer v.Close(ctx)
	fn, thrown, err := v.compile(ctx, string(source), file)
	if err != nil {
		return nil, err
	}
	if thrown {
		return nil, errors.New("the script doesn't parse")
	}
	size, err := v.call(ctx, "malloc", sizeBytes)
	if err != nil {
		return nil, err
	}
	ptr, err := v.call(ctx, "JS_WriteObject", v.jsctx, size, fn, objectBytecode)
	if err != nil {
		return nil, err
	}
	mem := v.module.Memory()
	n, ok := mem.Read(uint32(size), sizeBytes)
	if ptr == 0 || size == 0 || !ok {
		return nil, errors.New("QuickJS is out of memory")
	}
	code, ok := mem.Read(uint32(ptr), binary.LittleEndian.Uint32(n))
	if !ok {
		return nil, errors.New("QuickJS returned bytecode outside its memory")
	}
	return &Compiled{engine: e, file: file, bytecode: bytes.Clone(code)}, nil
}

// Start starts an instance with the script evaluated. The caller closes it.
func (c *Compiled) Start(ctx context.Context) (*Instance, error) {
	v, err := c.engine.instantiate(ctx, c.file)
	if err != nil {
		return nil, err
	}
	if err := v.load(ctx, c.bytecode); err != nil {
		v.Close(ctx)
		return nil, err
	}
	return v, nil
}

// Instance is one instance of QuickJS-NG, its own memory, with no filesystem, network, arguments
// or environment: only a clock. Its context has the language's built-ins and nothing of
// quickjs-libc (no std, no os), and no module loader, so an import finds nothing.
//
// An error from its methods means QuickJS itself stopped: the context is done, or it trapped,
// which it does when what runs takes it out of stack or memory.
type Instance struct {
	module api.Module
	file   string // the name the caller's own code runs as
	rt     uint64 // its JSRuntime*
	jsctx  uint64 // its JSContext*
}

func (e *engine) instantiate(ctx context.Context, file string) (*Instance, error) {
	module, err := e.runtime.InstantiateModule(ctx, e.module, wazero.NewModuleConfig().
		WithName("").
		WithStartFunctions("_initialize").
		WithSysWalltime().
		WithSysNanotime())
	if err != nil {
		return nil, fmt.Errorf("start QuickJS: %w", err)
	}
	v := &Instance{module: module, file: file}
	if err := v.init(ctx); err != nil {
		_ = module.Close(ctx)
		return nil, fmt.Errorf("start QuickJS: %w", err)
	}
	return v, nil
}

func (v *Instance) init(ctx context.Context) (err error) {
	if v.rt, err = v.call(ctx, "JS_NewRuntime"); err != nil {
		return err
	}
	if _, err = v.call(ctx, "JS_SetMemoryLimit", v.rt, MemoryLimit); err != nil {
		return err
	}
	if v.jsctx, err = v.call(ctx, "JS_NewContext", v.rt); err != nil {
		return err
	}
	if v.rt == 0 || v.jsctx == 0 {
		return errors.New("QuickJS could not allocate its runtime")
	}
	return nil
}

// Close discards the instance and its memory.
func (v *Instance) Close(ctx context.Context) { _ = v.module.Close(ctx) }

func (v *Instance) call(ctx context.Context, name string, args ...uint64) (uint64, error) {
	results, err := v.module.ExportedFunction(name).Call(ctx, args...)
	if err != nil || len(results) == 0 {
		return 0, err
	}
	return results[0], nil
}

// cstring copies s into the instance's memory, NUL-terminated. An instance is discarded after a
// run, so nothing it allocates is freed.
func (v *Instance) cstring(ctx context.Context, s string) (uint64, error) {
	ptr, err := v.call(ctx, "malloc", uint64(len(s)+1))
	if err != nil {
		return 0, err
	}
	if ptr == 0 || !v.module.Memory().Write(uint32(ptr), append([]byte(s), 0)) {
		return 0, errors.New("QuickJS is out of memory")
	}
	return ptr, nil
}

// evaluate runs source, named file, and drains the microtasks it queued. It returns the
// completion value, or thrown when the source threw, leaving the exception pending.
func (v *Instance) evaluate(ctx context.Context, source, file string, flags uint64) (value uint64, thrown bool, err error) {
	code, err := v.cstring(ctx, source)
	if err != nil {
		return 0, false, err
	}
	name, err := v.cstring(ctx, file)
	if err != nil {
		return 0, false, err
	}
	if value, err = v.call(ctx, "JS_Eval", v.jsctx, code, uint64(len(source)), name, flags); err != nil {
		return 0, false, err
	}
	if value>>32 == exceptionTag {
		return 0, true, nil
	}
	return value, false, v.drain(ctx)
}

// compile parses source, named file, into a function without running it.
func (v *Instance) compile(ctx context.Context, source, file string) (fn uint64, thrown bool, err error) {
	code, err := v.cstring(ctx, source)
	if err != nil {
		return 0, false, err
	}
	name, err := v.cstring(ctx, file)
	if err != nil {
		return 0, false, err
	}
	if fn, err = v.call(ctx, "JS_Eval", v.jsctx, code, uint64(len(source)), name, evalGlobal|evalCompileOnly); err != nil {
		return 0, false, err
	}
	return fn, fn>>32 == exceptionTag, nil
}

// load runs the script from its bytecode, as Exec runs source: it must not throw.
func (v *Instance) load(ctx context.Context, bytecode []byte) error {
	buf, err := v.call(ctx, "malloc", uint64(len(bytecode)))
	if err != nil {
		return err
	}
	if buf == 0 || !v.module.Memory().Write(uint32(buf), bytecode) {
		return errors.New("QuickJS is out of memory")
	}
	fn, err := v.call(ctx, "JS_ReadObject", v.jsctx, buf, uint64(len(bytecode)), objectBytecode)
	if err != nil {
		return err
	}
	if fn>>32 != exceptionTag {
		value, err := v.call(ctx, "JS_EvalFunction", v.jsctx, fn)
		if err != nil {
			return err
		}
		if value>>32 != exceptionTag {
			return v.drain(ctx)
		}
	}
	exception, err := v.call(ctx, "JS_GetException", v.jsctx)
	if err != nil {
		return err
	}
	text, err := v.string(ctx, exception)
	if err != nil {
		return err
	}
	return fmt.Errorf("the script threw: %s", text)
}

// drain runs the pending jobs (promise reactions, queueMicrotask's) until there are none.
func (v *Instance) drain(ctx context.Context) error {
	for {
		ran, err := v.call(ctx, "JS_ExecutePendingJob", v.rt, 0)
		if err != nil || int32(ran) <= 0 {
			return err
		}
	}
}

// RunScript runs a script the SDK's script hosts, such as a page's: a classic script in sloppy
// mode, as a page's <script> is, or a module, named file. thrown reports an exception it didn't
// catch, a module's rejection included, which is left in globalThis[ThrownGlobal].
func (v *Instance) RunScript(ctx context.Context, source, file string, module bool) (thrown bool, err error) {
	flags := uint64(evalGlobal)
	if module {
		flags = evalModule
	}
	value, thrown, err := v.evaluate(ctx, source, file, flags)
	if err != nil {
		return false, err
	}
	var exception uint64
	switch {
	case thrown:
		if exception, err = v.call(ctx, "JS_GetException", v.jsctx); err != nil {
			return false, err
		}
	case module:
		// A module's evaluation is a promise, rejected by what it threw.
		state, err := v.call(ctx, "JS_PromiseState", v.jsctx, value)
		if err != nil || int32(state) != promiseRejected {
			return false, err
		}
		if exception, err = v.call(ctx, "JS_PromiseResult", v.jsctx, value); err != nil {
			return false, err
		}
	default:
		return false, nil
	}
	global, err := v.call(ctx, "JS_GetGlobalObject", v.jsctx)
	if err != nil {
		return false, err
	}
	key, err := v.cstring(ctx, ThrownGlobal)
	if err != nil {
		return false, err
	}
	_, err = v.call(ctx, "JS_SetPropertyStr", v.jsctx, global, key, exception)
	return true, err
}

// Exec runs the caller's own code, which must not throw.
func (v *Instance) Exec(ctx context.Context, source string) error {
	_, err := v.Eval(ctx, source+"\n;''")
	return err
}

// Eval evaluates the caller's own code, whose completion value is a string, and returns it. That
// it throws is an error.
func (v *Instance) Eval(ctx context.Context, source string) (string, error) {
	value, thrown, err := v.evaluate(ctx, source, v.file, evalGlobal)
	if err != nil {
		return "", err
	}
	if thrown {
		exception, err := v.call(ctx, "JS_GetException", v.jsctx)
		if err != nil {
			return "", err
		}
		text, err := v.string(ctx, exception)
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("the caller's own code threw: %s", text)
	}
	return v.string(ctx, value)
}

// string is a JS value as a string.
func (v *Instance) string(ctx context.Context, value uint64) (string, error) {
	length, err := v.call(ctx, "malloc", sizeBytes)
	if err != nil {
		return "", err
	}
	ptr, err := v.call(ctx, "JS_ToCStringLen2", v.jsctx, length, value, 0)
	if err != nil {
		return "", err
	}
	mem := v.module.Memory()
	n, ok := mem.Read(uint32(length), sizeBytes)
	if ptr == 0 || length == 0 || !ok {
		return "", errors.New("QuickJS is out of memory")
	}
	s, ok := mem.Read(uint32(ptr), binary.LittleEndian.Uint32(n))
	if !ok {
		return "", errors.New("QuickJS returned a string outside its memory")
	}
	return string(s), nil
}
