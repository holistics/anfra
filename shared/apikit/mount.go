package apikit

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/appstep"
	"github.com/holistics/anfra/shared/apptracing"
	"github.com/holistics/anfra/shared/telemetry"
)

// OpRef names an op with its input type: what a host mounts an op by, so that
// its authorization reads the op's input, typed, and a derivation for another
// type does not compile. A registry whose ops hosts mount exports one per op
// they authorize on; Mount checks, at startup, that the op named takes In.
type OpRef[In any] struct{ Name string }

// Untyped refers to the op named name with its input untyped: for a host whose
// authorization does not read the input.
func Untyped(name string) OpRef[any] { return OpRef[any]{Name: name} }

// CheckRef reports whether ref names an op of set that takes ref's input: for
// a registry to test the refs it exports.
func CheckRef[Call, In any](set OpSet[Call], ref OpRef[In]) error {
	_, err := preparableOf(set, ref)
	return err
}

// Mounting is how a host serves another registry's op as it is — its name,
// schemas, handler and codes unchanged — under its own admission. Call is what
// the host's transports pass; Caller is the host's caller; BoundCall is what
// the mounted op is called with: its own registry's Call (the engine's
// Invocation, say); In is the op's input, as its OpRef says.
//
// A call runs Admit; then the op's decoding and preparation (Def.Prepare);
// then Authorize, on the prepared input; then Bind, with the caller Authorize
// answered; then the mounted op, on the same input, decoded once; then Answer,
// on its answer. A run it
// returns is the host's: submitted to the host's registry's executor, for the
// host's caller.
type Mounting[Call, Caller, BoundCall, In any] struct {
	// Admit resolves the call into the host's caller, or refuses it. It runs
	// before the input is read. Required.
	Admit func(ctx context.Context, call Call) (Caller, error)
	// Authorize checks what the caller may do with the input, as the op
	// prepared it, and answers the caller Bind gets: narrowed to what it was
	// authorized for, say. It must not change in. Nil: admission is all, and
	// Bind gets the caller Admit answered.
	Authorize func(ctx context.Context, call Call, caller Caller, in In) (Caller, error)
	// Bind builds what the mounted op is called with, for this caller.
	// Required.
	Bind func(ctx context.Context, caller Caller) (BoundCall, error)
	// Answer is what the caller gets of the op's own answer, such as that
	// answer with what the caller may not see left out: AnswerWith for an op
	// that answers once, AnswerRunWith for one that runs. Nil: the op's answer
	// as it is.
	Answer *Answer[Caller, In]
	// Failed is what the caller gets of the op's own refusal, err: err itself, or
	// what the host knows to say of it instead, such as that what the caller's page
	// shows is out of date. It isn't called for a failure of the host's own steps,
	// or of a run once it started. The codes it answers are the op's or the host's
	// (WithErrors). Nil: err as it is.
	Failed func(ctx context.Context, caller Caller, in In, err error) error
}

// Answer is a host's answer to a mounted op's caller, made from the op's own
// answer (Mounting.Answer). AnswerWith makes one for an op that answers once,
// AnswerRunWith one for an op that runs.
type Answer[Caller, In any] struct {
	out reflect.Type // the op's output, for AnswerWith
	run bool         // AnswerRunWith's
	fn  func(ctx context.Context, caller Caller, in In, out any) (any, error)
}

// AnswerWith is the answer fn gives: from the op's answer, of the op's output
// type Out, another of the same type, or an error. fn gets the caller
// Authorize answered and the prepared input. Mount refuses it, at startup, on
// an op whose output isn't Out.
func AnswerWith[Caller, In, Out any](fn func(ctx context.Context, caller Caller, in In, out Out) (Out, error)) *Answer[Caller, In] {
	return &Answer[Caller, In]{
		out: reflect.TypeFor[Out](),
		fn: func(ctx context.Context, caller Caller, in In, out any) (any, error) {
			return fn(ctx, caller, in, out.(Out)) // Out is the op's output: Mount checked it
		},
	}
}

// AnswerRunWith is the answer fn gives to a run: each value the run answers,
// every event of the op's own as it is streamed and its page when it is read
// as one, is what fn gives from it, of the same type, or an error, which ends
// the run. apikit's own events (start, status, end) pass as they are. fn gets
// the caller Authorize answered and the prepared input. Mount refuses it, at
// startup, on an op that doesn't run.
func AnswerRunWith[Caller, In any](fn func(ctx context.Context, caller Caller, in In, v any) (any, error)) *Answer[Caller, In] {
	return &Answer[Caller, In]{run: true, fn: fn}
}

// MountOption amends a mounted op's declaration for the host serving it: never
// its name or schemas, which are the op's, and its codes only by adding the
// host's own (WithErrors).
type MountOption func(*Meta)

// WithErrors declares the codes the host's own steps (Admit, Authorize, Bind)
// return for the op beyond the op's own and the implied ones, such as a
// refusal of its authorization: the op's declaration lists them, and strict
// mode holds the host's steps to them.
func WithErrors(codes ...apperr.AnyCode) MountOption {
	return func(m *Meta) {
		for _, c := range codes {
			if !slices.Contains(m.Errors, c.Code()) {
				m.Errors = append(m.Errors, c.Code())
			}
		}
	}
}

// AppendDoc adds what is particular to calling the op on this host after the
// op's own doc.
func AppendDoc(doc string) MountOption {
	return func(m *Meta) {
		if doc != "" {
			m.Doc = strings.TrimSpace(m.Doc + "\n\n" + doc)
		}
	}
}

// WithTimeout bounds the op on this host, as the op's own timeout does — its
// handler, and its run from when the run starts — when it is the tighter.
// Zero: the op's own.
func WithTimeout(d time.Duration) MountOption {
	return func(m *Meta) {
		if d > 0 {
			m.Timeout = d
		}
	}
}

// WithExt is the host's own declaration of the op (Def.Ext), for its
// transports and executor.
func WithExt(ext any) MountOption { return func(m *Meta) { m.Ext = ext } }

// Mount serves from's op that ref names in into, with m and opts. It panics, as
// Register does, on an op from does not hold, one that does not take ref's
// input, a name into already holds, or a malformed m.
func Mount[Call, Caller, BoundCall, In any](into *Registry[Call, Caller], from OpSet[BoundCall], ref OpRef[In], m Mounting[Call, Caller, BoundCall, In], opts ...MountOption) {
	inner, err := preparableOf(from, ref)
	switch {
	case err != nil:
		panic(err.Error())
	case m.Admit == nil || m.Bind == nil:
		panic(fmt.Sprintf("op %q: a mounting needs Admit and Bind", ref.Name))
	case m.Answer != nil && inner.EventTypes() != nil && !m.Answer.run:
		panic(fmt.Sprintf("op %q: runs, so its answer is AnswerRunWith's, over each event and its page", ref.Name))
	case m.Answer != nil && inner.EventTypes() == nil && m.Answer.run:
		panic(fmt.Sprintf("op %q: answers once, so its answer is AnswerWith's", ref.Name))
	case m.Answer != nil && !m.Answer.run && m.Answer.out != inner.OutType():
		panic(fmt.Sprintf("op %q: Answer gives %v, not the op's %v", ref.Name, m.Answer.out, inner.OutType()))
	}
	meta := inner.Meta()
	for _, opt := range opts {
		opt(&meta)
	}
	if group := GroupOf(ref.Name); into.groups[group] == "" {
		// The mounted op's group, as its registry describes it, unless the host
		// describes it itself.
		into.groups[group] = from.GroupSummary(group)
	}
	into.add(&mounted[Call, Caller, BoundCall, In]{inner: inner, m: m, meta: meta, step: stepFor(into.ns, ref.Name), params: into.params, callCtx: into.callCtx, executor: into.executor})
}

// preparable is an op whose input can be prepared apart from running it, which
// Mount needs to authorize on the prepared input: every op Register makes.
type preparable[Call any] interface {
	Op[Call]
	inType() reflect.Type
	prepareAny(rt *Runtime, raw []byte) (any, error)
	invokePrepared(ctx context.Context, rt *Runtime, call Call, in any, emit func(any) error) (any, error)
}

// preparableOf is the op of set that ref names, checked to take ref's input
// (any input, for an untyped ref).
func preparableOf[Call, In any](set OpSet[Call], ref OpRef[In]) (preparable[Call], error) {
	o, ok := set.Lookup(ref.Name)
	if !ok {
		return nil, fmt.Errorf("op %q: not in the registry to mount from", ref.Name)
	}
	p, ok := o.(preparable[Call])
	if !ok {
		return nil, fmt.Errorf("op %q: not a registered op (a mounted one cannot be mounted again)", ref.Name)
	}
	if want := reflect.TypeFor[In](); want.Kind() != reflect.Interface && p.inType() != want {
		return nil, fmt.Errorf("op %q: takes %v, not %v", ref.Name, p.inType(), want)
	}
	return p, nil
}

type mounted[Call, Caller, BoundCall, In any] struct {
	inner    preparable[BoundCall]
	m        Mounting[Call, Caller, BoundCall, In]
	meta     Meta
	step     appstep.Def
	params   func(Call) []any
	callCtx  func(context.Context, Call) context.Context
	executor Executor[Caller]
}

func (o *mounted[Call, Caller, BoundCall, In]) Meta() Meta { return o.meta }
func (o *mounted[Call, Caller, BoundCall, In]) InSchema(rt *Runtime) *huma.Schema {
	return o.inner.InSchema(rt)
}
func (o *mounted[Call, Caller, BoundCall, In]) OutType() reflect.Type { return o.inner.OutType() }
func (o *mounted[Call, Caller, BoundCall, In]) EventTypes() []reflect.Type {
	return o.inner.EventTypes()
}

// Invoke runs the host's steps, then the mounted op, within the host's timeout
// when it set one (the op's own still applies inside it). Every call is the
// host's private step for the op, around the mounted op's own.
func (o *mounted[Call, Caller, BoundCall, In]) Invoke(ctx context.Context, rt *Runtime, call Call, raw []byte) (any, error) {
	return o.invoke(ctx, rt, call, raw, nil)
}

// InvokeStream is Invoke, streaming the mounted op's Run.
func (o *mounted[Call, Caller, BoundCall, In]) InvokeStream(ctx context.Context, rt *Runtime, call Call, raw []byte, emit func(any) error) error {
	_, err := o.invoke(ctx, rt, call, raw, emit)
	return err
}

func (o *mounted[Call, Caller, BoundCall, In]) invoke(ctx context.Context, rt *Runtime, call Call, raw []byte, emit func(any) error) (_ any, err error) {
	ctx = callContext(ctx, o.callCtx, call)
	var params []any
	if o.params != nil {
		params = o.params(call)
	}
	ctx, span := apptracing.Start(ctx, o.step, params...)
	defer span.End(&err)
	apptracing.SetAttributes(ctx, telemetry.Op.Is(o.meta.Name))
	apptracing.RecordPayload(ctx, telemetry.OpInput, raw)

	caller, err := o.m.Admit(ctx, call)
	if err != nil {
		return nil, o.hostFailed(rt, err)
	}
	in, err := o.inner.prepareAny(rt, raw)
	if err != nil {
		return nil, err
	}
	annotate(ctx, in)
	if o.m.Authorize != nil {
		if caller, err = o.m.Authorize(ctx, call, caller, in.(In)); err != nil {
			return nil, o.hostFailed(rt, err)
		}
	}
	bound, err := o.m.Bind(ctx, caller)
	if err != nil {
		return nil, o.hostFailed(rt, err)
	}
	// A run the mounted op returns is the host's, for its caller, answered as
	// the host's Answer says; and the host's timeout, where it set one, bounds
	// the mounted op's own work as the op's does: its handler, and its run from
	// when it starts.
	submit := submitTo(o.executor, caller, o.meta)
	if o.m.Answer != nil && o.m.Answer.run {
		submit = o.answering(submit, caller, in.(In))
	}
	submitted := false // past the op's own refusals, for Failed
	ctx = withSubmitter(ctx, func(ctx context.Context, input any, work Work) (Execution, error) {
		submitted = true
		return submit(ctx, input, work)
	})
	if o.meta.Timeout != 0 {
		ctx = withHostTimeout(ctx, o.meta.Timeout)
	}
	out, err := o.inner.invokePrepared(ctx, rt, bound, in, emit)
	if err != nil && o.m.Failed != nil && !submitted {
		return nil, o.hostFailed(rt, o.m.Failed(ctx, caller, in.(In), err))
	}
	if err == nil && o.m.Answer != nil && !o.m.Answer.run { // a run's values were answered as it ran (answering)
		out, err = o.m.Answer.fn(ctx, caller, in.(In), out)
	}
	return recordOutput(ctx, emit)(out, err) // as the caller gets it
}

// hostFailed is err, a host's step failing, held in strict mode to the codes
// the op's declaration lists: the op's own, the host's (WithErrors), and the
// implied ones.
func (o *mounted[Call, Caller, BoundCall, In]) hostFailed(rt *Runtime, err error) error {
	if rt.Strict {
		checkCodes(rt, o.meta.Name, o.meta.Errors, err)
	}
	return err
}

// answering is submit, with the work it hands on answering each value of the
// op's own as the host's Answer says: the page, and each of the op's events.
func (o *mounted[Call, Caller, BoundCall, In]) answering(submit submitter, caller Caller, in In) submitter {
	events, page := o.inner.EventTypes(), o.inner.OutType()
	answer := func(ctx context.Context, v any) (any, error) {
		got, err := o.m.Answer.fn(ctx, caller, in, v)
		if err != nil {
			return nil, err
		}
		if reflect.TypeOf(got) != reflect.TypeOf(v) {
			return nil, fmt.Errorf("op %q: Answer gave a %T for a %T: it must give the same type", o.meta.Name, got, v)
		}
		return got, nil
	}
	return func(ctx context.Context, input any, work Work) (Execution, error) {
		inner := work
		work = Work{
			Page: func(ctx context.Context) (any, error) {
				out, err := inner.Page(ctx)
				if err != nil || reflect.TypeOf(out) != page {
					return out, err
				}
				return answer(ctx, out)
			},
			Stream: func(ctx context.Context, emit func(any) error) error {
				return inner.Stream(ctx, func(e any) error {
					if !slices.Contains(events, reflect.TypeOf(e)) {
						return emit(e) // apikit's own
					}
					got, err := answer(ctx, e)
					if err != nil {
						return err
					}
					return emit(got)
				})
			},
		}
		return submit(ctx, input, work)
	}
}

type hostTimeoutKey struct{}

// withHostTimeout is ctx carrying a mount's timeout, for the mounted op to
// bound its work by when it is the tighter; within mounts within mounts, the
// tightest.
func withHostTimeout(ctx context.Context, d time.Duration) context.Context {
	if outer, ok := hostTimeoutFrom(ctx); ok && outer <= d {
		return ctx
	}
	return context.WithValue(ctx, hostTimeoutKey{}, d)
}

func hostTimeoutFrom(ctx context.Context) (time.Duration, bool) {
	d, ok := ctx.Value(hostTimeoutKey{}).(time.Duration)
	return d, ok
}
