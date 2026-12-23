package telemetry_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/baggage"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/holistics/anfra/shared/telemetry"
)

// exportedAttrs starts a span in ctx, with settings, as a host that records
// its caller does (SpanLabeler, then the redactor), sets set on it as code would, and
// returns what is exported of it.
func exportedAttrs(t *testing.T, ctx context.Context, settings telemetry.Settings, set ...attribute.KeyValue) map[string]string {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSpanProcessor(telemetry.SpanLabeler{}),
		sdktrace.WithSpanProcessor(telemetry.NewSpanDataRedactor(rec, settings)),
	)
	_, span := tp.Tracer("t").Start(telemetry.WithSettings(ctx, settings), "op")
	span.SetAttributes(set...)
	span.End()
	attrs := map[string]string{}
	for _, a := range rec.Ended()[0].Attributes() {
		attrs[string(a.Key)] = a.Value.String()
	}
	return attrs
}

// withBaggage is ctx with a caller's baggage of members, key=value each.
func withBaggage(t *testing.T, members ...string) context.Context {
	t.Helper()
	b, err := baggage.Parse(strings.Join(members, ","))
	if err != nil {
		t.Fatal(err)
	}
	return baggage.ContextWithBaggage(context.Background(), b)
}

// allowed is the members of a caller's baggage that settings let into anfra.
func allowed(t *testing.T, settings telemetry.Settings, members ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, m := range telemetry.AllowedBaggage(baggage.FromContext(withBaggage(t, members...)), settings).Members() {
		out[m.Key()] = m.Value()
	}
	return out
}

// By default no baggage gets in, and with agent tracing on, the caller's session
// alone.
func TestByDefaultOnlyTheSessionGetsIn(t *testing.T) {
	if got := allowed(t, telemetry.Defaults(), "gen_ai.conversation.id=conv-1", "tenant.id=acme", "anfra.task.id=t_7f3a91c0d2e4"); len(got) != 0 {
		t.Errorf("agent tracing off: got %v, want none", got)
	}
	got := allowed(t, telemetry.Defaults().WithAgentTracing(true), "gen_ai.conversation.id=conv-1", "tenant.id=acme")
	if len(got) != 1 || got["gen_ai.conversation.id"] != "conv-1" {
		t.Errorf("got %v, want the session alone", got)
	}
}

// The members the settings include get in; never one of anfra's own keys, nor
// a long or odd value.
func TestTheIncludedBaggageGetsIn(t *testing.T) {
	settings := telemetry.Defaults().WithBaggageInclude([]string{"tenant.id", "user.*", "anfra.*", "error.type", "session.id", "note"})
	got := allowed(t, settings,
		"tenant.id=acme", "user.id=u-1", "user.role=admin", "other=x",
		"anfra.command.id=forged", "error.type=forged", "session.id=forged",
		"note="+strings.Repeat("x", 200))
	want := map[string]string{"tenant.id": "acme", "user.id": "u-1", "user.role": "admin"}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A span records the baggage that got in, as metadata, so even with data off,
// still never one of anfra's own keys. The session is session.id too.
func TestASpanRecordsTheBaggageThatGotIn(t *testing.T) {
	attrs := exportedAttrs(t, withBaggage(t, "gen_ai.conversation.id=conv-1", "tenant.id=acme", "anfra.command.id=forged"), telemetry.NewSettings(false, 0))
	if attrs["gen_ai.conversation.id"] != "conv-1" || attrs["session.id"] != "conv-1" || attrs["tenant.id"] != "acme" {
		t.Errorf("got %v", attrs)
	}
	if v, ok := attrs["anfra.command.id"]; ok {
		t.Errorf("anfra's own key recorded from baggage: %q", v)
	}
}

// The ids a host names its caller by go in its baggage too, for the calls it
// makes, as far as the settings let them in: with agent tracing on, the session alone, of
// anfra's own keys never another; with none, nothing.
func TestTheCallersIDsGoOnInItsBaggage(t *testing.T) {
	agents := telemetry.Defaults().WithAgentTracing(true)
	fields := map[string]string{"gen_ai.conversation.id": "s-1", "gen_ai.agent.name": "codex"}
	b := baggage.FromContext(telemetry.WithCallerBaggage(context.Background(), fields, agents))
	if b.Len() != 1 || b.Member("gen_ai.conversation.id").Value() != "s-1" {
		t.Errorf("default: baggage %q, want the session alone", b)
	}
	none := agents.WithBaggageInclude([]string{})
	if b = baggage.FromContext(telemetry.WithCallerBaggage(context.Background(), fields, none)); b.Len() != 0 {
		t.Errorf("none: baggage %q", b)
	}
	if b = baggage.FromContext(telemetry.WithCallerBaggage(context.Background(), nil, agents)); b.Len() != 0 {
		t.Errorf("no ids: baggage %q", b)
	}
	b = baggage.FromContext(telemetry.WithCallerBaggage(withBaggage(t, "gen_ai.conversation.id=conv-1"), map[string]string{"gen_ai.conversation.id": ""}, agents))
	if b.Member("gen_ai.conversation.id").Value() != "conv-1" {
		t.Errorf("an empty id replaced the caller's: baggage %q", b)
	}
}

// What a host names its caller by in code is recorded whatever its keys, and
// wins over the caller's baggage.
func TestAHostsOwnKeysAreRecorded(t *testing.T) {
	ctx := withBaggage(t, "gen_ai.conversation.id=from-baggage")
	ctx = telemetry.WithLabels(ctx, map[string]string{"gen_ai.conversation.id": "from-host", "workspace.id": "w-1"})
	attrs := exportedAttrs(t, ctx, telemetry.Defaults())
	if attrs["gen_ai.conversation.id"] != "from-host" || attrs["workspace.id"] != "w-1" {
		t.Errorf("got %v", attrs)
	}
}

// A caller's own key is recorded on that caller's spans only. A later span
// whose caller never named it leaves it out, as any undeclared key, though
// code set it there: what one caller sent never decides another's span.
func TestACallersKeyIsRecordedOnItsOwnSpansOnly(t *testing.T) {
	include := telemetry.Defaults().WithBaggageInclude([]string{"user.*"})
	alice := exportedAttrs(t, telemetry.WithAllowedBaggage(withBaggage(t, "user.id=42"), include), include)
	if alice["user.id"] != "42" {
		t.Fatalf("the caller's own key: got %v", alice)
	}
	bob := exportedAttrs(t, context.Background(), include, attribute.String("user.id", "bob@acme.com"))
	if v, ok := bob["user.id"]; ok {
		t.Errorf("another caller's key was recorded on a span whose caller never sent it: user.id=%q", v)
	}
	if d := bob["anfra.observability.dropped_keys"]; d != `["user.id"]` {
		t.Errorf("anfra.observability.dropped_keys = %q, want user.id", d)
	}
}

// A host that names its caller on a span already running, as the CLI does on
// its root span, has that span record its keys, and no other span.
func TestAHostsKeysOnARunningSpanAreItsOwn(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSpanProcessor(telemetry.SpanLabeler{}),
		sdktrace.WithSpanProcessor(telemetry.NewSpanDataRedactor(rec, telemetry.Defaults())),
	)
	ctx, root := tp.Tracer("t").Start(context.Background(), "root")
	_ = telemetry.WithLabels(ctx, map[string]string{"org.unit": "u-1"})
	root.End()
	_, other := tp.Tracer("t").Start(context.Background(), "other")
	other.SetAttributes(attribute.String("org.unit", "u-2"))
	other.End()

	got := map[string]map[string]string{}
	for _, s := range rec.Ended() {
		got[s.Name()] = attrNames(s.Attributes())
	}
	if got["root"]["org.unit"] != "u-1" {
		t.Errorf("root: %v, want the host's key", got["root"])
	}
	if v, ok := got["other"]["org.unit"]; ok {
		t.Errorf("other: org.unit=%q recorded, though no host named it there", v)
	}
}

// The include setting takes keys and patterns, separated by commas, and
// refuses what isn't one.
func TestBaggageIncludeIsResolved(t *testing.T) {
	resolve := func(v string) (telemetry.Settings, error) {
		return telemetry.Resolve(func(name string) string {
			switch name {
			case telemetry.BaggageIncludeVar:
				return v
			case telemetry.EnabledVar, telemetry.AgentTracingVar:
				return "1"
			}
			return ""
		})
	}
	settings, err := resolve("")
	if err != nil || !slices.Equal(settings.BaggageInclude(), []string{"gen_ai.conversation.id"}) || settings.SetBy(telemetry.BaggageIncludeVar) != "" {
		t.Errorf("unset: %v, %v", settings.BaggageInclude(), err)
	}
	settings, err = resolve(" tenant.id, user.* ,")
	if err != nil || !slices.Equal(settings.BaggageInclude(), []string{"tenant.id", "user.*"}) || settings.SetBy(telemetry.BaggageIncludeVar) != telemetry.BaggageIncludeVar {
		t.Errorf("set: %v, %v", settings.BaggageInclude(), err)
	}
	settings, err = resolve(" none ")
	if err != nil || len(settings.BaggageInclude()) != 0 || settings.SetBy(telemetry.BaggageIncludeVar) != telemetry.BaggageIncludeVar {
		t.Errorf("none: %v, %v", settings.BaggageInclude(), err)
	}
	if got := allowed(t, settings, "gen_ai.conversation.id=conv-1"); len(got) != 0 {
		t.Errorf("none let in %v", got)
	}
	for _, bad := range []string{",", "a[", "a b", "a/b", "none,gen_ai.conversation.id", strings.Repeat("k,", 17)} {
		var invalid *telemetry.InvalidSettingError
		if _, err := resolve(bad); !errors.As(err, &invalid) {
			t.Errorf("%q: %v, want it refused", bad, err)
		}
	}
}

// With agent tracing on, a task's id gets in whatever the allowlist says, none included, so a command
// the CLI forwards to anfra serve keeps its task there. Only a task's id, as
// anfra makes it, gets in, so it holds nothing of the user's, and the span
// records it even with data off.
func TestATasksIDGetsInOnlyAsOne(t *testing.T) {
	agents := telemetry.Defaults().WithAgentTracing(true)
	none := agents.WithBaggageInclude([]string{})
	for _, settings := range []telemetry.Settings{agents, none} {
		if got := allowed(t, settings, "anfra.task.id=t_7f3a91c0d2e4"); got["anfra.task.id"] != "t_7f3a91c0d2e4" {
			t.Errorf("a task's id: got %v", got)
		}
		for _, bad := range []string{"revenue", "t_7F3A91C0D2E4", "t_123"} {
			if got := allowed(t, settings, "anfra.task.id="+bad); len(got) != 0 {
				t.Errorf("%q got in: %v", bad, got)
			}
		}
	}
	b := baggage.FromContext(telemetry.WithCallerBaggage(context.Background(), map[string]string{"anfra.task.id": "t_7f3a91c0d2e4"}, agents))
	if b.Member("anfra.task.id").Value() != "t_7f3a91c0d2e4" {
		t.Errorf("the CLI's task isn't passed on: baggage %q", b)
	}
	attrs := exportedAttrs(t, withBaggage(t, "anfra.task.id=t_7f3a91c0d2e4"), telemetry.NewSettings(false, 0))
	if attrs["anfra.task.id"] != "t_7f3a91c0d2e4" {
		t.Errorf("a span with data off: got %v", attrs)
	}
}
