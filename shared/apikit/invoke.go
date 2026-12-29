package apikit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/apptracing"
	"github.com/holistics/anfra/shared/httpkit"
	"github.com/holistics/anfra/shared/telemetry"

	"github.com/holistics/anfra/shared/apikit/internal/decode"
)

// Invoke runs the op. Every call is a private step, op.<name>, so every op gets
// a span and an entry on its error's log line with no code in the module.
//
// The order is the order a client would fix things in: be admitted (signed in,
// in an org), send valid input, hold the permissions. Admission comes before
// the input is read, so a caller who may not call the op cannot probe its
// validation; authorization comes after it is prepared (Def.Prepare), since it
// may be derived from it.
func (o *registered[Call, Caller, In, Out]) Invoke(ctx context.Context, rt *Runtime, r Call, raw []byte) (any, error) {
	return o.invoke(ctx, rt, r, raw, nil)
}

// InvokeStream is Invoke for an op that returns a Run, emitting its events
// rather than answering its page.
func (o *registered[Call, Caller, In, Out]) InvokeStream(ctx context.Context, rt *Runtime, r Call, raw []byte, emit func(any) error) error {
	if o.events == nil {
		return fmt.Errorf("op %q does not stream: it returns no Run", o.decl.Name)
	}
	_, err := o.invoke(ctx, rt, r, raw, emit)
	return err
}

// invoke runs the op; with emit, streaming its Run.
func (o *registered[Call, Caller, In, Out]) invoke(ctx context.Context, rt *Runtime, r Call, raw []byte, emit func(any) error) (_ any, err error) {
	ctx = callContext(ctx, o.callCtx, r)
	var params []any
	if o.params != nil {
		params = o.params(r)
	}
	ctx, span := apptracing.Start(ctx, o.step, params...)
	defer span.End(&err)
	apptracing.SetAttributes(ctx, telemetry.Op.Is(o.decl.Name))
	apptracing.RecordPayload(ctx, telemetry.OpInput, raw)

	c, err := o.adm.Admit(ctx, r)
	if err != nil {
		return nil, err
	}
	in, err := o.prepare(rt, raw)
	if err != nil {
		return nil, err
	}
	annotate(ctx, in)
	return recordOutput(ctx, emit)(o.run(ctx, rt, r, c, in, emit))
}

// invokePrepared runs the op on an input prepare answered, for a host that
// mounts it (Mount): the op's own admission, authorization and handler, with
// nothing decoded again. With emit, streaming its Run.
func (o *registered[Call, Caller, In, Out]) invokePrepared(ctx context.Context, rt *Runtime, r Call, in any, emit func(any) error) (_ any, err error) {
	if emit != nil && o.events == nil {
		return nil, fmt.Errorf("op %q does not stream: it returns no Run", o.decl.Name)
	}
	ctx = callContext(ctx, o.callCtx, r)
	var params []any
	if o.params != nil {
		params = o.params(r)
	}
	ctx, span := apptracing.Start(ctx, o.step, params...)
	defer span.End(&err)
	apptracing.SetAttributes(ctx, telemetry.Op.Is(o.decl.Name))

	c, err := o.adm.Admit(ctx, r)
	if err != nil {
		return nil, err
	}
	return o.run(ctx, rt, r, c, in.(In), emit)
}

// An op's span is named by telemetry.Op, and its payloads are recorded as the
// span events telemetry.OpInput, its input as sent, and telemetry.OpOutput,
// its answer, as a Payloader says when it is one, each only when data is on. A
// streamed answer isn't recorded.

// recordOutput passes an op's answer through, recording it when it answered
// one, not a stream.
func recordOutput(ctx context.Context, emit func(any) error) func(any, error) (any, error) {
	return func(out any, err error) (any, error) {
		if err == nil && emit == nil && out != nil {
			apptracing.RecordPayload(ctx, telemetry.OpOutput, out)
		}
		return out, err
	}
}

// callContext is ctx as the host gives it to an op for call (CallContext).
func callContext[Call any](ctx context.Context, fn func(context.Context, Call) context.Context, call Call) context.Context {
	if fn == nil {
		return ctx
	}
	return fn(ctx, call)
}

func (o *registered[Call, Caller, In, Out]) inType() reflect.Type { return reflect.TypeFor[In]() }

func (o *registered[Call, Caller, In, Out]) prepareAny(rt *Runtime, raw []byte) (any, error) {
	return o.prepare(rt, raw)
}

// prepare is raw decoded and validated against In's schema, then prepared
// (Def.Prepare): the input authorization and the handler see.
func (o *registered[Call, Caller, In, Out]) prepare(rt *Runtime, raw []byte) (In, error) {
	in, err := decode.InputTo[In](rt.Schemas, o.InSchema(rt), raw)
	if err != nil || o.decl.Prepare == nil {
		return in, err
	}
	return o.decl.Prepare(in)
}

// RequestLogged is an op's input that adds to its request's log record:
// RequestLogAttrs are attributes of http.request that an op adds
// (httpkit.Annotate), such as the Data App the call comes from.
type RequestLogged interface {
	RequestLogAttrs() []slog.Attr
}

// annotate adds what in says of itself to the request's log record, once it is
// prepared, so a call refused afterwards is logged with it too.
func annotate(ctx context.Context, in any) {
	if l, ok := in.(RequestLogged); ok {
		httpkit.Annotate(ctx, l.RequestLogAttrs()...)
	}
}

// run authorizes the admitted caller c on the prepared input, then answers it.
func (o *registered[Call, Caller, In, Out]) run(ctx context.Context, rt *Runtime, r Call, c Caller, in In, emit func(any) error) (any, error) {
	if o.adm.Authorize != nil {
		if err := o.adm.Authorize(ctx, r, c, in); err != nil {
			return nil, err
		}
	}
	if emit != nil && rt.Strict {
		emit = o.checkedEmit(rt, emit)
	}
	out, err := o.answer(ctx, rt, c, in, emit)
	if err != nil {
		if rt.Strict {
			o.checkDeclared(rt, err)
		}
		return nil, err
	}
	if rt.Strict && emit == nil {
		if err := decode.CheckOutput(rt.Schemas, o.OutType(), out); err != nil {
			panic(fmt.Sprintf("op %q: %v", o.decl.Name, err))
		}
	}
	return out, nil
}

// answer is the op's answer: its handler's output; or, when the handler returns
// a Run, the run submitted to its executor and executed in the form asked — a
// stream, with emit, which starts once the executor has taken the run; or a
// page. A mounted op's run is its host's: submitted to the mounting registry's
// executor, for its caller.
//
// The op's timeout bounds its own work: the handler, and the run from when it
// starts — when the executor calls its Page or Stream — not what the executor
// does before (waiting for capacity, say). So no executor has a timeout to
// apply, and each run's deadline is its own, wherever it runs.
func (o *registered[Call, Caller, In, Out]) answer(ctx context.Context, rt *Runtime, c Caller, in In, emit func(any) error) (any, error) {
	timeout := o.decl.Timeout
	if timeout == 0 {
		timeout = DefaultTimeout
	}
	if host, ok := hostTimeoutFrom(ctx); ok && host < timeout {
		timeout = host
	}
	out, err := withTimeout(ctx, rt, timeout, func(ctx context.Context) (Out, error) { return o.decl.Handle(ctx, c, in) })
	if err != nil {
		return nil, err
	}
	r, ok := any(out).(run)
	if !ok {
		return out, nil
	}
	submit, mounted := submitterFrom(ctx)
	if !mounted {
		submit = submitTo(o.executor, c, o.Meta())
	}
	exec, err := submit(ctx, in, r.work().within(rt, timeout))
	if err != nil {
		return nil, err // refused: an ordinary error, nothing sent yet
	}
	if emit == nil {
		return exec.Page(ctx)
	}
	// The stream starts: what fails from here on ends it rather than answering
	// an error.
	if err := emit(StreamStart{Type: "start", ID: exec.ID}); err != nil {
		// Its client is gone before the run began. The execution is executed
		// still — every execution is, once — but cancelled, so it ends at once,
		// and its executor sees the end of what it took.
		gone, cancel := context.WithCancelCause(ctx)
		cancel(err)
		_ = exec.Stream(gone, emit)
		return nil, err
	}
	return nil, exec.Stream(ctx, emit)
}

// withTimeout is fn within timeout. Running out of it is the host's to name
// (Runtime.Timeout) — unless parent ended first, which is the caller going
// away.
func withTimeout[T any](parent context.Context, rt *Runtime, timeout time.Duration, fn func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	out, err := fn(ctx)
	if err != nil && rt.Timeout != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) && parent.Err() == nil {
		return out, rt.Timeout(err)
	}
	return out, err
}

// checkedEmit is emit checking each of the op's own events against its event
// schema, as strict mode checks an output.
func (o *registered[Call, Caller, In, Out]) checkedEmit(rt *Runtime, emit func(any) error) func(any) error {
	return func(e any) error {
		t := reflect.TypeOf(e)
		if !slices.Contains(o.events, t) {
			if slices.Contains(slices.Collect(maps.Values(reservedEvents)), t) {
				return emit(e)
			}
			panic(fmt.Sprintf("op %q: emitted a %v, which is none of its events", o.decl.Name, t))
		}
		if err := decode.CheckOutput(rt.Schemas, t, e); err != nil {
			panic(fmt.Sprintf("op %q: event: %v", o.decl.Name, err))
		}
		return emit(e)
	}
}

// implied are the public codes apikit itself produces, which no op declares.
var implied = []apperr.Code{apperr.InternalServerError, apperr.InvalidRequest.Code()}

func (o *registered[Call, Caller, In, Out]) checkDeclared(rt *Runtime, err error) {
	checkCodes(rt, o.decl.Name, o.Meta().Errors, err)
}

// checkCodes panics unless err's public code is one of codes, apikit's own, or
// the host's implied ones: strict mode's check of what an op returns.
func checkCodes(rt *Runtime, op string, codes []apperr.Code, err error) {
	pub := apperr.From(err).Code.Public()
	if slices.Contains(implied, pub) || slices.Contains(rt.Implied, pub) || pub == rt.timeoutCode() {
		return
	}
	for _, c := range codes {
		if c.Public() == pub {
			return
		}
	}
	panic(fmt.Sprintf("op %q returned %s, which it does not declare in Errors", op, pub))
}
