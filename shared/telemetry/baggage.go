package telemetry

import (
	"context"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"go.opentelemetry.io/otel/baggage"
)

// A caller can name itself in W3C baggage (docs/designs/observability.md): its
// session, its tenant, its user. Baggage is the caller's, not anfra's, so a
// host lets through, wherever baggage enters it, only the members its
// settings name (BaggageIncludeVar, AllowedBaggage), never one in anfra's own
// keys, and only short, plain values, whoever the caller. What gets through is
// what a span records, and what anfra sends on to its sidecars. It never
// sends baggage out of its deployment.
//
// What a host names its caller by in code (WithLabels, an invocation's
// Attribution) is its own choice, so is recorded whatever its keys.

// maxBaggageValue bounds how long a caller's baggage value a span records may
// be.
const maxBaggageValue = 128

// baggageKeys are the keys anfra declares that a caller may still set through
// baggage: the ids it names a caller by. Every other declared key is anfra's.
var baggageKeys = map[string]bool{"gen_ai.conversation.id": true}

// formattedKeys are anfra's keys a caller may set through baggage while agent
// tracing is on, whatever the allowlist says, but only in their own format, which holds nothing of the
// user's: a task's id, which the CLI passes to the anfra serve it forwards a
// command to, as it passes the session.
var formattedKeys = map[string]func(string) bool{TaskID.String(): ValidTaskID}

// taskIDPattern is a task's id: t_ and 12 lowercase hex digits.
var taskIDPattern = regexp.MustCompile(`^t_[0-9a-f]{12}$`)

// ValidTaskID reports whether id is a task's id, as anfra makes one
// (internal/command/task).
func ValidTaskID(id string) bool { return taskIDPattern.MatchString(id) }

// AllowedBaggage is the members of a caller's baggage b that s lets into
// anfra: matching an include pattern (BaggageIncludeVar), or a task's id while
// agent tracing is on, not anfra's, and short. A host applies it wherever baggage
// enters, from any caller: an HTTP request's header (httpkit), an MCP call's
// _meta, the CLI's BAGGAGE.
func AllowedBaggage(b baggage.Baggage, s Settings) baggage.Baggage {
	kept := safeMembers(b, func(key string) bool {
		if formattedKeys[key] != nil {
			return s.AgentTracing()
		}
		return includes(s.BaggageInclude(), key)
	})
	out, err := baggage.New(kept...)
	if err != nil {
		return baggage.Baggage{}
	}
	return out
}

// WithAllowedBaggage is ctx with only the members of its baggage that s lets
// into anfra (AllowedBaggage).
func WithAllowedBaggage(ctx context.Context, s Settings) context.Context {
	b := baggage.FromContext(ctx)
	if b.Len() == 0 {
		return ctx
	}
	return baggage.ContextWithBaggage(ctx, AllowedBaggage(b, s))
}

// WithCallerBaggage is ctx with fields, the ids a host names its caller by
// (WithLabels), also in its baggage, as far as s lets them in
// (AllowedBaggage): sent with each call made in ctx, so the spans of the
// processes it calls, a forwarded anfra serve or a sidecar, carry them too. Of
// anfra's own keys, only gen_ai.conversation.id and a task's id get through.
// Empty values are left out.
func WithCallerBaggage(ctx context.Context, fields map[string]string, s Settings) context.Context {
	b := baggage.FromContext(ctx)
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		if fields[k] == "" {
			continue // as WithLabels leaves it out, so a member the caller sent stays
		}
		m, err := baggage.NewMemberRaw(k, fields[k])
		if err != nil {
			continue
		}
		if next, err := b.SetMember(m); err == nil {
			b = next
		}
	}
	if b.Len() == 0 {
		return ctx
	}
	return baggage.ContextWithBaggage(ctx, AllowedBaggage(b, s))
}

// WithPropagatedLabels is ctx with labels on what this process records
// (WithLabels), and in its baggage, as far as s lets them in, for the calls made
// in ctx, so a forwarded anfra serve and the sidecars record them too
// (WithCallerBaggage). Every door names its caller through it, so each names it
// the same way.
func WithPropagatedLabels(ctx context.Context, labels map[string]string, s Settings) context.Context {
	if len(labels) == 0 {
		return ctx
	}
	return WithCallerBaggage(WithLabels(ctx, labels), labels, s)
}

// safeMembers is b's members that can name a caller and that keep says get
// in: not anfra's, short and plain.
func safeMembers(b baggage.Baggage, keep func(key string) bool) []baggage.Member {
	var out []baggage.Member
	for _, m := range b.Members() {
		if keep(m.Key()) && !anfras(m.Key()) && plain(m.Value()) && wellFormed(m.Key(), m.Value()) {
			out = append(out, m)
		}
	}
	return out
}

// callerBaggage is ctx's baggage, as fields: what got into anfra
// (AllowedBaggage), so the members a span records are those its host let in,
// checked again for safety only.
func callerBaggage(ctx context.Context) map[string]string {
	members := safeMembers(baggage.FromContext(ctx), func(string) bool { return true })
	if len(members) == 0 {
		return nil
	}
	out := make(map[string]string, len(members))
	for _, m := range members {
		out[m.Key()] = m.Value()
	}
	return out
}

// includes reports whether a pattern names key.
func includes(patterns []string, key string) bool {
	for _, p := range patterns {
		if ok, _ := path.Match(p, key); ok {
			return true
		}
	}
	return false
}

// anfras reports whether key is one of anfra's own, which a caller's baggage
// never sets: in its namespace, or declared, other than a caller's id or a
// formatted key.
func anfras(key string) bool {
	if formattedKeys[key] != nil {
		return false
	}
	if strings.HasPrefix(key, "anfra.") {
		return true
	}
	return Declared(key) && !baggageKeys[key]
}

// wellFormed reports whether v is in key's format, for a formatted key; any
// other key's value is.
func wellFormed(key, v string) bool {
	f := formattedKeys[key]
	return f == nil || f(v)
}

// plain reports whether v can name a caller: short, with no control character.
func plain(v string) bool {
	if v == "" || len(v) > maxBaggageValue {
		return false
	}
	return !strings.ContainsFunc(v, unicode.IsControl)
}

// allLabels is every label of ctx: its baggage, as its host let it in, and what
// its host put there (WithLabels), which wins on the same key. Its keys are
// recorded on a span started in ctx, and no other (spanPolicy).
func allLabels(ctx context.Context) map[string]string {
	fromBaggage := callerBaggage(ctx)
	host := labelsOf(ctx)
	if len(fromBaggage) == 0 {
		return host
	}
	labels := maps.Clone(fromBaggage)
	maps.Copy(labels, host)
	return labels
}
