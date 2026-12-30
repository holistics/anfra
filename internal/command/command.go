// Package command is the framework anfra's commands are written in: a Def
// declares one, Define checks it, and the Command it makes is what every surface
// reads: the CLI builds its flags from it, `anfra serve` serves it as the op
// core.<name>, and the registry (internal/app) describes it. The commands
// themselves live in the packages under this one, a package per group, so what a
// group shares stays its own.
package command

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/shared/apikit"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/jsonkit"
)

// Def is the single definition of one anfra operation: what it takes (In),
// what it answers (Out), and how it runs. It drives every surface: the CLI
// builds the command and its flags from it, `anfra serve` serves it as the op
// core.<Name>, and Describe publishes it.
//
// In is a struct whose fields are the command's args, described by field tags
// (see Arg); it is also the op's input type. Out is the answer: Run returns one,
// and Valid, if set, judges it. Out may be an apikit.Run, for a command that
// answers as it works: its page is then the answer, and its events what the op
// streams.
type Def[In, Out any] struct {
	// Name is dotted by group: "query.compile" is the CLI's `query compile`, and
	// the op core.query.compile.
	Name  string
	Short string // one line
	// Long is optional full usage. --help and MCP show it instead of Short,
	// so it opens with Short's point.
	Long string
	// Needs declares the sidecars the command needs for in (so the one-shot CLI
	// knows what to spawn; under `serve` they are all warm regardless). Nil: none.
	Needs func(in In) Sidecars
	// Normalize is the input as the command reads it, its args' spelling
	// aside: a name trimmed, say. It runs with defaults applied, before Check, and
	// what it answers is what a host authorizes on and Run gets. It reads nothing
	// but the input. Nil: the input as decoded.
	Normalize func(in In) In
	// Check refuses an input its schema accepts but the command cannot run: a
	// rule between args, which the schema does not state. It runs before Run,
	// with defaults applied, and a refused input needs no sidecar, so the
	// one-shot CLI spawns none for it. It reads nothing but the input: it runs
	// before a host authorizes the call. Nil: the schema is all.
	Check func(in In) error
	// CheckCallOrigin refuses what the command may not do for where the call
	// started. Required when In has a CallOrigin, whose own Check runs too, so a
	// command that knows where its calls start can't leave it unheeded.
	CheckCallOrigin CallOriginChecks[In]
	Run             func(ctx context.Context, cc CommandContext, in In) (Out, error)
	// Valid reports whether an answer is valid. Set for a command whose job is
	// to judge something (a validator, a health check): an answer it reports
	// invalid is still an answer, carrying its verdict, not an error. Nil: every
	// answer is valid.
	Valid func(out Out) bool
	// Errors are the codes Run itself fails with, beyond those every command can
	// (undecided permissions, invalid args), and sidecar_unavailable and
	// sidecar_exited, implied by Needs.
	Errors []apperr.AnyCode
	// ReadOnly: the command changes nothing. Idempotent: running it again with
	// the same input has no further effect. NonDestructive: it changes things,
	// but only adds to them. Published on the op (see apikit.Def).
	ReadOnly       bool
	Idempotent     bool
	NonDestructive bool
	// Timeout bounds the command as an op; zero means apikit's default.
	Timeout time.Duration
	// Events are the types of a Run's events, when they are several (see
	// apikit.Def.Events).
	Events []any
}

// OpName is the op a command is served as: core.<command>.
func OpName(command string) string { return "core." + command }

// Command is a registered Def, its types erased: what the registry holds and
// every surface reads. Only Define makes one.
type Command interface {
	Name() string
	Short() string
	Long() string
	// Args are the command's args, parsed from its In.
	Args() []Arg
	// Output is the type of the command's answer: a Run's page, for a command
	// that returns one.
	Output() reflect.Type
	// CanBeInvalid reports whether the command's answer carries a verdict.
	CanBeInvalid() bool
	// Errors are the codes the command can fail with: those every command can be
	// refused with before it runs (undecided permissions, invalid args),
	// sidecar_unavailable and sidecar_exited when it needs a sidecar, and its own.
	Errors() []apperr.Code
	// Needs is the sidecars the command needs for this input, as the op's JSON;
	// none when it does not decode or Check refuses it, since the op will refuse it.
	Needs(input []byte) Sidecars
	// Valid is an answer's verdict: an Out from an in-process call, or its JSON
	// from a server. A command that judges nothing answers true.
	Valid(out any) (bool, error)
	// Check is what the command would refuse input with before running, as
	// the op's JSON, without running it: decoded, its defaults applied,
	// Normalize, Check; nil when it would run. Not its schema's checks. For a
	// caller asking ahead, as a console warning of a flag missing.
	Check(input []byte) error
	// Register serves the command as its op in reg.
	Register(reg *apikit.Registry[CommandContext, CommandContext])
}

// Define registers nothing: it checks d and returns it as a Command, for the
// registry. Its In's tags are parsed here, so a malformed one panics at
// startup.
func Define[In, Out any](d Def[In, Out]) Command {
	if d.Name == "" || d.Short == "" || d.Run == nil {
		panic("command: a command needs a Name, a Short and a Run")
	}
	args, err := parseArgs(reflect.TypeFor[In]())
	if err != nil {
		panic(fmt.Sprintf("command %s: %v", d.Name, err))
	}
	if _, ok := any(new(In)).(huma.SchemaTransformer); len(args) > 0 && !ok {
		// Without it, the op's schema would miss the groups and required strings.
		panic(fmt.Sprintf("command %s: its input needs TransformSchema, returning ArgsSchema", d.Name))
	}
	origin, parentOrigin := originField[CallOrigin](reflect.TypeFor[In]()), originField[ParentCallOrigin](reflect.TypeFor[In]())
	if parentOrigin != nil && origin == nil {
		panic(fmt.Sprintf("command %s: its input has a parent call origin, so it needs a call origin too", d.Name))
	}
	if missing := d.CheckCallOrigin.missing(); origin != nil && len(missing) > 0 {
		panic(fmt.Sprintf("command %s: its input has a call origin, so it needs CheckCallOrigin.%s", d.Name, strings.Join(missing, " and ")))
	}
	return &command[In, Out]{def: d, args: args, origin: origin, parentOrigin: parentOrigin}
}

type command[In, Out any] struct {
	def  Def[In, Out]
	args []Arg
	// origin and parentOrigin are the indexes of In's CallOrigin and ParentCallOrigin
	// (originField), nil without one.
	origin, parentOrigin []int
}

func (c *command[In, Out]) Name() string         { return c.def.Name }
func (c *command[In, Out]) Short() string        { return c.def.Short }
func (c *command[In, Out]) Long() string         { return c.def.Long }
func (c *command[In, Out]) Args() []Arg          { return cloneArgs(c.args) }
func (c *command[In, Out]) Output() reflect.Type { return apikit.OutputType(reflect.TypeFor[Out]()) }
func (c *command[In, Out]) CanBeInvalid() bool   { return c.def.Valid != nil }

func (c *command[In, Out]) Errors() []apperr.Code {
	codes := []apperr.Code{errcode.DataPermsMissing, apperr.ValidationFailed.Code()}
	if c.def.Needs != nil {
		codes = append(codes, errcode.SidecarUnavailable, errcode.SidecarExited.Code())
	}
	if c.origin != nil {
		codes = append(codes, errcode.DatasetNotListedInApp)
	}
	for _, e := range c.def.Errors {
		if !slices.Contains(codes, e.Code()) {
			codes = append(codes, e.Code())
		}
	}
	return codes
}

func (c *command[In, Out]) Needs(input []byte) Sidecars {
	if c.def.Needs == nil {
		return Sidecars{}
	}
	var in In
	if len(input) > 0 && jsonkit.Unmarshal(input, &in) != nil {
		return Sidecars{}
	}
	in, err := c.prepare(in)
	if err != nil {
		return Sidecars{}
	}
	return c.def.Needs(in)
}

// prepare is in as the command runs it: its unset defaults applied, then
// Normalize, then its call origin's Check and its own. The op's Prepare.
func (c *command[In, Out]) prepare(in In) (In, error) {
	applyDefaults(c.args, &in)
	if c.def.Normalize != nil {
		in = c.def.Normalize(in)
	}
	if err := checkOrigins(originOf[CallOrigin](in, c.origin), originOf[ParentCallOrigin](in, c.parentOrigin)); err != nil {
		return in, err
	}
	if c.def.Check != nil {
		if err := c.def.Check(in); err != nil {
			return in, err
		}
	}
	return in, nil
}

func (c *command[In, Out]) Check(input []byte) error {
	var in In
	if err := jsonkit.Unmarshal(input, &in); err != nil {
		return err
	}
	_, err := c.prepare(in)
	return err
}

func (c *command[In, Out]) Valid(out any) (bool, error) {
	if c.def.Valid == nil {
		return true, nil
	}
	switch v := out.(type) {
	case []byte:
		var o Out
		if err := jsonkit.Unmarshal(v, &o); err != nil {
			return false, fmt.Errorf("decode %s's answer: %w", c.def.Name, err)
		}
		return c.def.Valid(o), nil
	case Out:
		return c.def.Valid(v), nil
	}
	return false, fmt.Errorf("%s answered a %T, not a %s", c.def.Name, out, reflect.TypeFor[Out]())
}

// Register serves the command as the op core.<Name>: its In validated against
// its schema, then prepared (its unset defaults applied, Normalize, Check) —
// what a host authorizes on — then Run.
func (c *command[In, Out]) Register(reg *apikit.Registry[CommandContext, CommandContext]) {
	// The codes that mean the host built the invocation wrong are not the core
	// API's: a host that states the caller's data permissions, as every host
	// must, and refuses what they cannot apply, never answers with them
	// (NewRuntime implies them).
	var errs []apperr.AnyCode
	for _, code := range c.Errors() {
		if !slices.Contains(HostMistakes, code) {
			errs = append(errs, code)
		}
	}
	apikit.Register(reg, admission, &apikit.Def[CommandContext, In, Out]{
		Name: OpName(c.def.Name), Summary: c.def.Short, Doc: c.def.Long, Errors: errs,
		ReadOnly: c.def.ReadOnly, Idempotent: c.def.Idempotent, NonDestructive: c.def.NonDestructive, Timeout: c.def.Timeout, HTTP: true, MCP: true, Events: c.def.Events,
		Prepare: c.prepare,
		Handle:  c.run,
	})
}

// run is Run, once the check for where the call started has let it.
func (c *command[In, Out]) run(ctx context.Context, cc CommandContext, in In) (Out, error) {
	cc, err := c.def.CheckCallOrigin.check(ctx, cc, originOf[CallOrigin](in, c.origin), originOf[ParentCallOrigin](in, c.parentOrigin), in)
	if err != nil {
		var none Out
		return none, err
	}
	return c.def.Run(ctx, cc, in)
}
