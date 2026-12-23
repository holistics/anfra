package telemetry

import (
	"context"
	"slices"
	"sync"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/holistics/anfra/shared/apperr"
)

// NewSpanDataRedactor is the span processor that removes from every span the
// data its settings don't let it record, in its attributes, its events and its
// error status, before next, the exporter's batcher, sees it. It covers every
// span, whoever started it: anfra's own and a library's. Each span follows the
// settings of the context it was started in (WithSettings), or fallback, the
// host's, when that has none.
//
// A declared attribute or event that is data is recorded only when data is. A
// key declared as left out never is. A key that isn't declared is left out too,
// and named in anfra.observability.dropped_keys: the registry test fails on it
// before it ships, and one it misses fails safe. The exception is a key the
// span's own caller is named by (allLabels, WithLabels): metadata on
// that span, and on no other. A span's error status keeps its text only when
// that is a public error code or PanicStatus.
//
// The code that records a payload checks the settings first too, so a payload
// that is off is never encoded (apptracing.RecordPayload). The redactor is what
// makes the settings hold for every attribute, however it was set.
func NewSpanDataRedactor(next sdktrace.SpanProcessor, fallback Settings) sdktrace.SpanProcessor {
	return &spanDataRedactor{next: next, fallback: fallback}
}

type spanDataRedactor struct {
	next     sdktrace.SpanProcessor
	fallback Settings
}

// spanPolicy is how the redactor records one span: the settings of the context
// it started in, and the keys its own caller is named by.
type spanPolicy struct {
	settings Settings
	mu       sync.Mutex
	caller   map[string]bool
}

// callerKey reports whether key names the span's own caller.
func (p *spanPolicy) callerKey(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.caller[key]
}

// addCallerKeys makes fields' keys name the span's own caller.
func (p *spanPolicy) addCallerKeys(fields map[string]string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k := range fields {
		p.caller[k] = true
	}
}

// live is the policy of each span the redactor has seen start and not yet end,
// so WithLabels can name the caller on a span already running. An entry
// lives as long as its span, so live holds only spans in flight.
var live sync.Map // trace.SpanID → *spanPolicy

// policyOf is the policy of the running span in ctx; nil when no redactor
// sees it.
func policyOf(ctx context.Context) *spanPolicy {
	v, ok := live.Load(trace.SpanFromContext(ctx).SpanContext().SpanID())
	if !ok {
		return nil
	}
	return v.(*spanPolicy)
}

func (r *spanDataRedactor) OnStart(parent context.Context, span sdktrace.ReadWriteSpan) {
	settings, ok := SettingsFrom(parent)
	if !ok {
		settings = r.fallback
	}
	policy := &spanPolicy{settings: settings, caller: map[string]bool{}}
	policy.addCallerKeys(allLabels(parent))
	live.Store(span.SpanContext().SpanID(), policy)
	r.next.OnStart(parent, span)
}

func (r *spanDataRedactor) OnEnd(span sdktrace.ReadOnlySpan) {
	policy := &spanPolicy{settings: r.fallback}
	if v, ok := live.LoadAndDelete(span.SpanContext().SpanID()); ok {
		policy = v.(*spanPolicy)
	}
	r.next.OnEnd(redact(span, policy))
}

func (r *spanDataRedactor) Shutdown(ctx context.Context) error   { return r.next.Shutdown(ctx) }
func (r *spanDataRedactor) ForceFlush(ctx context.Context) error { return r.next.ForceFlush(ctx) }

// redact is span as its policy lets it be recorded.
func redact(span sdktrace.ReadOnlySpan, policy *spanPolicy) sdktrace.ReadOnlySpan {
	settings := policy.settings
	var dropped []string
	out := redactedSpan{ReadOnlySpan: span, attrs: redactAttributes(span.Attributes(), policy, &dropped), status: span.Status()}
	for _, e := range span.Events() {
		def, ok := classify(e.Name, policy)
		if !ok {
			dropped = append(dropped, e.Name)
			continue
		}
		if !records(def, settings) {
			continue
		}
		e.Attributes = redactAttributes(e.Attributes, policy, &dropped)
		out.events = append(out.events, e)
	}
	if len(dropped) > 0 {
		slices.Sort(dropped)
		out.attrs = append(out.attrs, attribute.StringSlice(DroppedKeys.String(), slices.Compact(dropped)))
	}
	if out.status.Code == codes.Error && !holdsNoData(out.status.Description) && !settings.RecordsData() {
		out.status.Description = ""
	}
	return out
}

// records reports whether a declared key is recorded under settings.
func records(def keyDef, settings Settings) bool {
	return !def.leftOut && (!def.data || settings.RecordsData())
}

// holdsNoData reports whether a status text is one code chose: a public error
// code, or PanicStatus. Anything else is a message, which may hold data.
func holdsNoData(status string) bool {
	return status == PanicStatus || apperr.IsPublicName(status)
}

// redactAttributes is attrs as the span's policy lets them be recorded, adding
// the name of each undeclared key it leaves out to dropped.
func redactAttributes(attrs []attribute.KeyValue, policy *spanPolicy, dropped *[]string) []attribute.KeyValue {
	out := make([]attribute.KeyValue, 0, len(attrs))
	for _, a := range attrs {
		def, ok := classify(string(a.Key), policy)
		if !ok {
			*dropped = append(*dropped, string(a.Key))
			continue
		}
		if records(def, policy.settings) {
			out = append(out, a)
		}
	}
	return out
}

// redactedSpan is a span with what the settings leave of its attributes, events
// and status.
type redactedSpan struct {
	sdktrace.ReadOnlySpan
	attrs  []attribute.KeyValue
	events []sdktrace.Event
	status sdktrace.Status
}

func (s redactedSpan) Attributes() []attribute.KeyValue { return s.attrs }
func (s redactedSpan) Events() []sdktrace.Event         { return s.events }
func (s redactedSpan) Status() sdktrace.Status          { return s.status }

// RecordError records err on span as an exception event when settings record
// data, with its stack when stack is set. The status is the caller's to set.
func RecordError(span trace.Span, settings Settings, err error, stack bool) {
	if err == nil || !span.IsRecording() || !settings.RecordsData() {
		return
	}
	span.RecordError(err, trace.WithStackTrace(stack))
}
