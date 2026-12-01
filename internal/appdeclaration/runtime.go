package appdeclaration

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"

	quickjs "github.com/aperturerobotics/go-quickjs-wasi-reactor"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

// sdkScript is web/sdk/src/declaration, built by the SDK's build (web/sdk/scripts/declaration.mjs).
//
//go:embed sdk.js
var sdkScript string

const (
	// timeBudget bounds what a definition runs: its scripts and its load events.
	timeBudget = 2 * time.Second
	// memoryLimit bounds what QuickJS allocates for a run.
	memoryLimit = 128 << 20
	// memoryPages bounds the instance's whole memory, QuickJS's own data and stack with it, in wasm
	// pages of 64 KiB: a backstop to memoryLimit.
	memoryPages = 4096
)

// sdkFile is the name the SDK entry runs as, in an error's stack.
const sdkFile = "anfra-declaration.js"

// thrownGlobal is where a script's uncaught exception is left for the SDK entry to read.
const thrownGlobal = "__anfraThrown"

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

// engine is QuickJS compiled once per process, with the SDK entry compiled to its bytecode once
// too; each run instantiates it afresh and loads the bytecode, rather than parsing the entry again.
type engine struct {
	runtime wazero.Runtime
	module  wazero.CompiledModule
	sdk     []byte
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
	e := &engine{runtime: runtime, module: module}
	if e.sdk, err = e.compileSDK(ctx); err != nil {
		return nil, fmt.Errorf("compile the SDK: %w", err)
	}
	return e, nil
})

// compileSDK is the SDK entry as QuickJS bytecode, compiled in an instance of its own. Bytecode is
// only ever read back by the same QuickJS build, and only ours: QuickJS doesn't verify it.
func (e *engine) compileSDK(ctx context.Context) ([]byte, error) {
	v, err := e.instantiate(ctx)
	if err != nil {
		return nil, err
	}
	defer v.close(ctx)
	fn, thrown, err := v.compile(ctx, sdkScript, sdkFile)
	if err != nil {
		return nil, err
	}
	if thrown {
		return nil, errors.New("the SDK entry doesn't parse")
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
	return bytes.Clone(code), nil
}

// vm is one instance of QuickJS-NG, its own memory, with no filesystem, network, arguments or
// environment: only a clock. Its context has the language's built-ins and nothing of quickjs-libc
// (no std, no os), and no module loader, so an import finds nothing.
type vm struct {
	module api.Module
	rt     uint64 // its JSRuntime*
	jsctx  uint64 // its JSContext*
}

func (e *engine) instantiate(ctx context.Context) (*vm, error) {
	module, err := e.runtime.InstantiateModule(ctx, e.module, wazero.NewModuleConfig().
		WithName("").
		WithStartFunctions("_initialize").
		WithSysWalltime().
		WithSysNanotime())
	if err != nil {
		return nil, fmt.Errorf("start QuickJS: %w", err)
	}
	v := &vm{module: module}
	if err := v.init(ctx); err != nil {
		_ = module.Close(ctx)
		return nil, fmt.Errorf("start QuickJS: %w", err)
	}
	return v, nil
}

func (v *vm) init(ctx context.Context) (err error) {
	if v.rt, err = v.call(ctx, "JS_NewRuntime"); err != nil {
		return err
	}
	if _, err = v.call(ctx, "JS_SetMemoryLimit", v.rt, memoryLimit); err != nil {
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

func (v *vm) close(ctx context.Context) { _ = v.module.Close(ctx) }

func (v *vm) call(ctx context.Context, name string, args ...uint64) (uint64, error) {
	results, err := v.module.ExportedFunction(name).Call(ctx, args...)
	if err != nil || len(results) == 0 {
		return 0, err
	}
	return results[0], nil
}

// cstring copies s into the vm's memory, NUL-terminated. The vm is discarded after a run, so
// nothing it allocates is freed.
func (v *vm) cstring(ctx context.Context, s string) (uint64, error) {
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
func (v *vm) evaluate(ctx context.Context, source, file string, flags uint64) (value uint64, thrown bool, err error) {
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
func (v *vm) compile(ctx context.Context, source, file string) (fn uint64, thrown bool, err error) {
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

// load runs the SDK entry from its bytecode, as exec runs source: it must not throw.
func (v *vm) load(ctx context.Context, bytecode []byte) error {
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
	return fmt.Errorf("the SDK entry threw: %s", text)
}

// drain runs the pending jobs (promise reactions, queueMicrotask's) until there are none.
func (v *vm) drain(ctx context.Context) error {
	for {
		ran, err := v.call(ctx, "JS_ExecutePendingJob", v.rt, 0)
		if err != nil || int32(ran) <= 0 {
			return err
		}
	}
}

// eval runs a definition's script: a classic script in sloppy mode, as a page's <script> is, or a
// module. thrown reports an exception it didn't catch, a module's rejection included, which is
// left in globalThis[thrownGlobal]. An error means QuickJS itself stopped: the run's time ran out,
// or it trapped.
func (v *vm) eval(ctx context.Context, source, file string, module bool) (thrown bool, err error) {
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
	key, err := v.cstring(ctx, thrownGlobal)
	if err != nil {
		return false, err
	}
	_, err = v.call(ctx, "JS_SetPropertyStr", v.jsctx, global, key, exception)
	return true, err
}

// exec runs the run's own code, which must not throw.
func (v *vm) exec(ctx context.Context, source string) error {
	_, err := v.evalString(ctx, source+"\n;''")
	return err
}

// evalString evaluates the run's own code, whose completion value is a string, and returns it.
// That it throws is an error.
func (v *vm) evalString(ctx context.Context, source string) (string, error) {
	value, thrown, err := v.evaluate(ctx, source, sdkFile, evalGlobal)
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
		return "", fmt.Errorf("the run's own code threw: %s", text)
	}
	return v.string(ctx, value)
}

// string is a JS value as a string.
func (v *vm) string(ctx context.Context, value uint64) (string, error) {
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
