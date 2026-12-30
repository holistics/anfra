package httpkit

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/holistics/anfra/shared/apperr"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/baggage"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/holistics/anfra/shared/apptracing"
	"github.com/holistics/anfra/shared/requestid"
	"github.com/holistics/anfra/shared/telemetry"

	"github.com/holistics/anfra/shared/logkit"
)

// eventRequest is the one record of each request answered
// (docs/designs/logs.md).
var eventRequest = logkit.DefineEvent("http.request",
	"A request was answered: its outcome, and its error's code and scope if it failed, at the scope's level.",
	"request_id", "method", "path", "status", "duration", "op", "canceled", "code", "scope", "internal_code", "error",
	"data_app", "data_app_call", "data_app_exploratory")

// annotatable are the attributes of the request's record that the op serving
// it adds (Annotate), beside the ones the request itself gives:
//   - data_app: the id of the Data App the call comes from, as its input says;
//   - data_app_call: what in the Data App it's for: the kind and the name,
//     after the app's name if it has one, such as query/byDept or
//     builder/filter/region;
//   - data_app_exploratory: true for a query opened from the Data App, which
//     isn't one of the app's own.
var annotatable = []string{"data_app", "data_app_call", "data_app_exploratory"}

// assignRequestID mints the request's id, returns it in the Request-Id header —
// so a failure without a body still carries it — and puts it in the context for
// the renderer and the log line.
func assignRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := requestid.New()
		w.Header().Set("Request-Id", id)
		next.ServeHTTP(w, r.WithContext(requestid.With(r.Context(), id)))
	})
}

// traceRequests starts the request's root span, carrying the request id as
// h.request.id, so a request id leads to its trace in one query
// (error_handling.md §The request id). The span is named by its method until
// the request is routed (Routed), then by its method and route.
//
// Unless trusted, the endpoint is public: a traceparent from a browser or any
// other caller starts no trace of ours, since a caller could otherwise choose
// our trace ids and sampling. It is kept as a link. Of any caller's baggage,
// only the members settings allow get in (telemetry.AllowedBaggage): what
// the caller names itself by on our spans, and sends on to the sidecars.
func traceRequests(next http.Handler, trusted bool, settings telemetry.Settings) http.Handler {
	tagged := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apptracing.SetAttributes(r.Context(), telemetry.RequestID.Is(requestid.From(r.Context())))
		next.ServeHTTP(w, r)
	})
	traced := otelhttp.NewHandler(tagged, "",
		otelhttp.WithPublicEndpointFn(func(*http.Request) bool { return !trusted }),
		// otelhttp names the span when it starts, and again when it ends if the
		// request has a mux pattern, which an enclosing mux sets ("/api/"). Both
		// go through here, so both use the route once there is one.
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
			if rt, _ := r.Context().Value(routeKey{}).(*string); rt != nil && *rt != "" {
				return r.Method + " " + *rt
			}
			return r.Method
		}),
	)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if values := r.Header.Values("Baggage"); len(values) > 0 {
			r = r.Clone(r.Context())
			r.Header.Del("Baggage")
			if b, err := baggage.Parse(strings.Join(values, ",")); err == nil {
				if b = telemetry.AllowedBaggage(b, settings); b.Len() > 0 {
					r.Header.Set("Baggage", b.String())
				}
			}
		}
		ctx := context.WithValue(r.Context(), routeKey{}, new(string))
		traced.ServeHTTP(w, r.WithContext(context.WithValue(ctx, methodKey{}, r.Method)))
	})
}

// routeKey holds the route the request was served by, once it is known;
// methodKey its method, which names the span with it.
type (
	routeKey  struct{}
	methodKey struct{}
)

// Routed records the operation a request was routed to: op names it on the log
// line, and route, the pattern it matched ("/api/<op>", "/rpc/<name>", "/mcp"),
// names the root span with the request's method, as OpenTelemetry's HTTP
// conventions name a server span, and labels the request's metrics. An
// unrouted request keeps its method alone, so a stream of junk paths cannot
// create a span name or metric series each.
func Routed(ctx context.Context, op, route string) {
	setOp(ctx, op)
	if rt, _ := ctx.Value(routeKey{}).(*string); rt != nil {
		*rt = route
	}
	method, _ := ctx.Value(methodKey{}).(string)
	if method == "" {
		method = http.MethodPost
	}
	span := trace.SpanFromContext(ctx)
	span.SetName(method + " " + route)
	apptracing.SetAttributes(ctx, telemetry.HTTPRoute.Is(route))
	if l, ok := otelhttp.LabelerFromContext(ctx); ok {
		l.Add(semconv.HTTPRoute(route))
	}
}

// entry is what the request's log line reports beyond the request itself,
// filled in as the request is served.
type entry struct {
	op       string
	attrs    []slog.Attr
	err      error
	canceled bool
	unlogged bool
}

type entryKey struct{}

func entryOf(ctx context.Context) *entry {
	e, _ := ctx.Value(entryKey{}).(*entry)
	return e
}

func setOp(ctx context.Context, name string) {
	if e := entryOf(ctx); e != nil {
		e.op = name
	}
}

func setError(ctx context.Context, err error) {
	if e := entryOf(ctx); e != nil {
		e.err = err
	}
}

// Annotate adds attrs to the request's log record: what the op serving it read
// in its input, such as the Data App the call comes from. Each must be one of
// the record's attributes an op adds (annotatable): another is a mistake in
// the op, which panics. Outside a request, it does nothing.
func Annotate(ctx context.Context, attrs ...slog.Attr) {
	e := entryOf(ctx)
	if e == nil {
		return
	}
	for _, a := range attrs {
		if !slices.Contains(annotatable, a.Key) {
			panic(fmt.Sprintf("httpkit: %q isn't an attribute an op adds to http.request", a.Key))
		}
		e.attrs = append(e.attrs, a)
	}
}

// Canceled records that the client went away before a response: the log line
// says so, at info, and nothing is written to it.
func Canceled(ctx context.Context) {
	if e := entryOf(ctx); e != nil {
		e.canceled = true
	}
}

// Unlogged says the request needs no log line of its own, since its handler wrote what it did
// to the log: a report that is itself a line, say. A request that fails is logged all the same.
func Unlogged(ctx context.Context) {
	if e := entryOf(ctx); e != nil {
		e.unlogged = true
	}
}

// recorder notes the status a handler wrote.
type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logRequests writes one log line per request: the request id, the op, the
// status, the duration, and for a failure the public code, the internal code if
// any, the scope, and the whole chain — err.Error(), with sensitive parameters
// redacted. The level follows the scope: user info, client warn, server error.
// A canceled request whose client is gone logs at info.
func logRequests(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		e := &entry{}
		rec := &recorder{ResponseWriter: w}
		next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), entryKey{}, e)))
		if e.unlogged && e.err == nil && !e.canceled && rec.status < http.StatusBadRequest {
			return
		}

		attrs := []slog.Attr{
			slog.Any(logkit.EventKey, eventRequest),
			slog.String("request_id", requestid.From(r.Context())),
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rec.status),
			slog.Duration("duration", time.Since(start)),
		}
		if e.op != "" {
			attrs = append(attrs, slog.String("op", e.op))
		}
		attrs = append(attrs, e.attrs...)
		level := slog.LevelInfo
		switch {
		case e.canceled:
			attrs = append(attrs, slog.Bool("canceled", true))
		case e.err != nil:
			fe := apperr.From(e.err)
			pub := codesOf(r.Context()).Served(fe.Code)
			attrs = append(attrs, slog.String("code", pub.String()), slog.String("scope", string(pub.Scope())))
			if fe.Code != pub {
				attrs = append(attrs, slog.String("internal_code", fe.Code.Qualified()))
			}
			attrs = append(attrs, slog.String("error", e.err.Error()))
			switch pub.Scope() {
			case apperr.Client:
				level = slog.LevelWarn
			case apperr.Server:
				level = slog.LevelError
			}
		}
		logger.LogAttrs(r.Context(), level, "Request handled", attrs...)
	})
}

// recoverPanics turns a panic into internal_server_error. The panic and its stack
// go to the log line; the client gets only the generic message. A panic after the
// response has started cannot be rendered, and is only logged.
// http.ErrAbortHandler is the standard library's signal to abort silently, and is
// passed on.
func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &recorder{ResponseWriter: w}
		defer func() { //nolint:contextcheck // it renders through r, whose context it uses
			p := recover()
			if p == nil {
				return
			}
			if p == http.ErrAbortHandler { //nolint:errorlint // a sentinel compared by identity, as net/http does
				panic(p)
			}
			err := fmt.Errorf("panic: %v\n%s", p, debug.Stack())
			if rec.status != 0 {
				setError(r.Context(), err)
				return
			}
			WriteError(rec, r, err)
		}()
		next.ServeHTTP(rec, r)
	})
}
