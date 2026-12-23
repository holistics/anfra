// Package appdeclaration reads a Data App's declaration: what its definition declares when it runs
// (its title and settings, its queries, controls and mappings), exactly as App.toJSON() returns it
// in a running page, without a browser or a host.
//
// Two things read it. ReadText reads an app that is written out as data, in the definition's
// application/anfra-app script, from the text alone. Reader runs the definition, for an app that
// its code creates: its inline scripts, against the SDK's declaration bundle
// (@holistics/anfra-sdk/declaration.js), which the host provides, with a backend that runs
// nothing, in an SDK script's sandbox (internal/sdkscript). The scripts reach nothing but what the
// run gives them: no network, no filesystem. See docs/designs/app-declaration.md.
//
// It reads no repo: a platform calls Reader.Read on a revision's file, without the file on disk.
package appdeclaration

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/holistics/anfra/internal/sdkscript"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/jsonkit"
)

// Result is what a definition declares: one declaration per app it creates, and what kept the
// declaration from being complete.
type Result struct {
	Apps     []map[string]any `json:"apps" doc:"each app the definition creates, in creation order, as its App.toJSON() returns it: its title and settings, queries, filters, date drills, and mappings"`
	Problems []Problem        `json:"problems" doc:"what may have kept the declaration from being complete: a script that threw, a limit the run hit, or no app at all. Empty when the declaration is complete."`
}

// Complete reports whether nothing kept the declaration from being whole. A permission decided on
// an incomplete one should fail closed.
func (r Result) Complete() bool { return len(r.Problems) == 0 }

// Problem is something that may have kept a declaration from being complete.
type Problem struct {
	Kind    ProblemKind `json:"kind" enum:"script_error,limit,no_app" doc:"\"script_error\": a script threw, and what it would have declared after that is missing. \"limit\": the run took too long or used too much memory, and was stopped. \"no_app\": the definition creates no app."`
	Message string      `json:"message"`
	Line    int         `json:"line,omitzero" doc:"the line in the definition the script threw from, when it is known"`
}

// ProblemKind is what kind of thing kept a declaration from being complete.
type ProblemKind string

const (
	ScriptError ProblemKind = "script_error"
	Limit       ProblemKind = "limit"
	NoApp       ProblemKind = "no_app"
)

// timeBudget bounds what a definition runs: its scripts and its load events.
const timeBudget = 2 * time.Second

// sdkFile is the name the SDK's declaration bundle runs as, in an error's stack.
const sdkFile = "anfra-declaration.js"

// protocol is the version of the contract between this package and the bundle: what the bundle's
// setup and declare take, what thrown and fire are given, and the JSON its read returns. It is
// web/sdk/src/declaration's `protocol`, and changes with it.
const protocol = 2

// Reader reads definitions with one SDK's declaration bundle, compiled once.
type Reader struct {
	sdk *sdkscript.Compiled
}

// NewReader compiles the bundle, the SDK's declaration entry (@holistics/anfra-sdk/declaration.js),
// and QuickJS, once for the process. It refuses a bundle that is not one, or whose protocol is not
// the one this package speaks.
func NewReader(bundle []byte) (*Reader, error) {
	ctx := context.Background()
	sdk, err := sdkscript.Compile(ctx, bundle, sdkFile)
	if err != nil {
		return nil, fmt.Errorf("compile the declaration bundle: %w", err)
	}
	if err := checkProtocol(ctx, sdk); err != nil {
		return nil, err
	}
	return &Reader{sdk: sdk}, nil
}

// checkProtocol runs the bundle in an instance of its own, and checks it speaks protocol.
func checkProtocol(ctx context.Context, sdk *sdkscript.Compiled) error {
	v, err := sdk.Start(ctx)
	if err != nil {
		return fmt.Errorf("evaluate the declaration bundle: %w", err)
	}
	defer v.Close(ctx)
	got, err := v.Eval(ctx, "typeof __anfraDeclaration === 'object' && __anfraDeclaration !== null ? String(__anfraDeclaration.protocol) : ''")
	if err != nil {
		return err
	}
	switch got {
	case "":
		return errors.New("the bundle is not the SDK's declaration bundle: it defines no __anfraDeclaration")
	case fmt.Sprint(protocol):
		return nil
	}
	return fmt.Errorf("the bundle speaks protocol %s, and this version of anfra reads protocol %d: use the SDK version this anfra is built for", got, protocol)
}

// Read runs a definition and returns what its apps declare, as the SDK checks it against datasets,
// show's answer for the repo: a query on a dataset or a field that isn't there throws, as it would
// in a browser. The definition's scripts and events are stopped after timeBudget, or when it uses
// more than sdkscript.MemoryLimit, and then its result has what was declared before that. An error means
// the run could not take place at all.
func (r *Reader) Read(ctx context.Context, definition []byte, datasets []anfranode.ShowDataset) (Result, error) {
	shown, err := jsonkit.Marshal(datasets)
	if err != nil {
		return Result{}, fmt.Errorf("encode the datasets: %w", err)
	}
	page, err := r.newPage(ctx, shown)
	if err != nil {
		return Result{}, err
	}
	defer page.close(context.WithoutCancel(ctx))

	// The budget is the definition's: QuickJS's compile and the SDK's setup, before, are anfra's.
	runCtx, cancel := context.WithTimeout(ctx, timeBudget)
	defer cancel()
	res := page.run(runCtx, scriptsOf(definition))
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	// After another problem, an app may have been lost with it: a limit keeps none of what its own
	// script declared, and a throw skips the rest of its script.
	if len(res.Apps) == 0 && res.Complete() {
		res.Problems = append(res.Problems, Problem{Kind: NoApp, Message: "The definition creates no app: none of its scripts calls Anfra.createApp or Anfra.loadApp."})
	}
	return res, nil
}

// page is a definition's page: an instance with the bundle evaluated and provisioned.
type page struct {
	sdk *sdkscript.Instance
}

func (r *Reader) newPage(ctx context.Context, datasets []byte) (*page, error) {
	v, err := r.sdk.Start(ctx)
	if err != nil {
		return nil, fmt.Errorf("evaluate the SDK: %w", err)
	}
	// JSON is a JavaScript expression.
	if err := v.Exec(ctx, "__anfraDeclaration.setup("+string(datasets)+")"); err != nil {
		v.Close(ctx)
		return nil, fmt.Errorf("provision the SDK: %w", err)
	}
	return &page{sdk: v}, nil
}

func (p *page) close(ctx context.Context) { p.sdk.Close(ctx) }

// definitionFile is the name each of the definition's scripts runs as, so an error's stack names
// the line it threw from (web/sdk/src/declaration).
const definitionFile = "definition.html"

// run runs the definition's scripts, as a browser runs a page's, then fires its load events, and
// reads what its apps declare. A limit stops it with what was declared before.
func (p *page) run(ctx context.Context, scripts []script) Result {
	var last Result
	step := func(do func() error) bool {
		res, err := Result{}, do()
		if err == nil {
			res, err = p.read(ctx)
		}
		if err != nil {
			last.Problems = append(last.Problems, limitOf(ctx))
			return false
		}
		last = res
		return true
	}
	for _, s := range scripts {
		if !step(func() error { return p.runScript(ctx, s) }) {
			return last
		}
	}
	for _, event := range []string{"DOMContentLoaded", "load"} {
		if !step(func() error { return p.fire(ctx, event) }) {
			return last
		}
	}
	return last
}

func (p *page) runScript(ctx context.Context, s script) error {
	if s.declares {
		text, err := jsonkit.Marshal(s.source)
		if err != nil {
			return err
		}
		return p.sdk.Exec(ctx, "__anfraDeclaration.declare("+string(text)+")")
	}
	// Padded to its line, so an error's line is the definition's.
	source := strings.Repeat("\n", s.line-1) + s.source
	thrown, err := p.sdk.RunScript(ctx, source, definitionFile, s.module)
	if err != nil || !thrown {
		return err
	}
	return p.sdk.Exec(ctx, "__anfraDeclaration.thrown(globalThis."+sdkscript.ThrownGlobal+")")
}

func (p *page) fire(ctx context.Context, event string) error {
	return p.sdk.Exec(ctx, "__anfraDeclaration.fire('"+event+"')")
}

func (p *page) read(ctx context.Context) (Result, error) {
	out, err := p.sdk.Eval(ctx, "__anfraDeclaration.read()")
	if err != nil {
		return Result{}, err
	}
	var res Result
	if err := jsonkit.Unmarshal([]byte(out), &res); err != nil {
		return Result{}, fmt.Errorf("read the declaration: %w", err)
	}
	return res, nil
}

// limitOf is the problem a run that stopped with an error stopped on: it ran out of time, or the
// wasm trapped, or the run's own code failed after the definition's, which QuickJS does when the
// definition runs it out of stack or memory.
func limitOf(ctx context.Context) Problem {
	if ctx.Err() != nil {
		return Problem{Kind: Limit, Message: fmt.Sprintf("The definition's scripts ran for longer than %s, so the run was stopped.", timeBudget)}
	}
	return Problem{Kind: Limit, Message: "The definition ran out of stack or memory, so the run was stopped."}
}
