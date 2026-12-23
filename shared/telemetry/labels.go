// Package telemetry labels what an invocation records, every span started in its
// context and every log record logged with it: with its caller's ids, and its
// host's own, such as the repo's.
//
// A host knows its caller (a session, a tenant, a user, a request id) and puts
// it in the context with WithLabels, before the work starts. Spans take the
// labels from the span processor (SpanLabeler), which the host installs on its
// tracer provider, and log records from NewLogLabeler's handler. With nothing
// put there, they add nothing.
//
// A key is the span attribute's name, OpenTelemetry's where its conventions
// name one (gen_ai.conversation.id, gen_ai.agent.name). Log keys are snake_case
// (docs/designs/logs.md), so on a log record each dot becomes an underscore:
// gen_ai.conversation.id is logged as gen_ai_conversation_id.
//
// For observation only: nothing that decides what a command does reads it.
//
// Ported from anfra-cloud's shared/telemetry (identity.go), which names its
// caller the same way with fixed fields.
package telemetry

import (
	"context"
	"maps"
	"slices"
	"strings"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

type labelsKey struct{}

// WithLabels is ctx with labels on every span started in it and every record
// logged with it, added to any it has already (a key given again takes the new
// value). The span current in ctx, started before the labels were known, gets
// them too: for the CLI, the command's root span. Empty values are left out.
// The labels stay in this process: WithPropagatedLabels sends them on.
func WithLabels(ctx context.Context, labels map[string]string) context.Context {
	added := map[string]string{}
	for k, v := range labels {
		if k != "" && v != "" {
			added[k] = v
		}
	}
	if len(added) == 0 {
		return ctx
	}
	merged := maps.Clone(labelsOf(ctx))
	if merged == nil {
		merged = map[string]string{}
	}
	maps.Copy(merged, added)
	if policy := policyOf(ctx); policy != nil {
		policy.addCallerKeys(added) // the running span's own caller, named late
	}
	trace.SpanFromContext(ctx).SetAttributes(spanAttributes(added)...)
	return context.WithValue(ctx, labelsKey{}, merged)
}

// labelsOf is what WithLabels put in ctx; nil for nothing.
func labelsOf(ctx context.Context) map[string]string {
	m, _ := ctx.Value(labelsKey{}).(map[string]string)
	return m
}

// spanAttributes are labels as span attributes, in key order, with the session's id
// also as session.id (SessionID), last, so it wins over a label of that name.
// Log records keep the one name.
func spanAttributes(labels map[string]string) []attribute.KeyValue {
	var attrs []attribute.KeyValue
	for _, k := range slices.Sorted(maps.Keys(labels)) {
		attrs = append(attrs, attribute.String(k, labels[k]))
	}
	if id := labels[ConversationID.String()]; id != "" {
		attrs = append(attrs, attribute.String(SessionID.String(), id))
	}
	return attrs
}

// LogKey is a label's key on a log record: its span name, snake_case.
func LogKey(k string) string { return strings.ReplaceAll(k, ".", "_") }

// SpanLabeler is the span processor that puts the labels of its context on
// every span started there, those WithLabels gave it and those its baggage holds
// (callerBaggage), whoever starts it: anfra's own spans, otelhttp's and a
// library's. Install it on the tracer provider before its exporter's batcher
// (sdktrace.WithSpanProcessor).
type SpanLabeler struct{}

var _ sdktrace.SpanProcessor = SpanLabeler{}

// OnStart puts the labels on span.
func (SpanLabeler) OnStart(parent context.Context, span sdktrace.ReadWriteSpan) {
	if labels := allLabels(parent); len(labels) > 0 {
		span.SetAttributes(spanAttributes(labels)...)
	}
}

// OnEnd does nothing: a span's attributes are set when it starts.
func (SpanLabeler) OnEnd(sdktrace.ReadOnlySpan) {}

// Shutdown does nothing: SpanLabeler holds nothing.
func (SpanLabeler) Shutdown(context.Context) error { return nil }

// ForceFlush does nothing: SpanLabeler holds nothing.
func (SpanLabeler) ForceFlush(context.Context) error { return nil }
