package telemetry

import (
	"context"
	"fmt"
	"path"
	"strconv"
	"strings"
)

// The user's data in spans is one switch (docs/designs/observability.md, user
// data): on, it is recorded as it is; off, it is left out. Everything that
// isn't data is anfra's own, and always recorded.

// EnabledVar is the switch that turns observability on: 1 or 0, off unless set
// to 1. An endpoint alone says where traces would go, and sends none.
const EnabledVar = "ANFRA_EXPERIMENTAL_OBSERVABILITY"

// DataVar is the switch that records the user's data in spans: 1 or 0, on
// unless set to 0. The CLI warns when it is on by default and traces leave the
// machine (internal/telemetry, GuardWarnings).
const DataVar = "ANFRA_EXPERIMENTAL_TRACE_DATA"

// SidecarVar is DataVar as a spawned sidecar reads it, resolved: 1 or 0.
const SidecarVar = "H_OTEL_DATA"

// AgentTracingVar is the switch that names, on what a call records, the coding
// agent's session and task it was made for: 1 or 0, off unless set to 1, and
// while observability is off (EnabledVar).
const AgentTracingVar = "ANFRA_EXPERIMENTAL_AGENT_TRACING"

// PayloadLimitVar is how many bytes of each payload a span records, at most.
const PayloadLimitVar = "ANFRA_EXPERIMENTAL_TRACE_PAYLOAD_LIMIT"

// BaggageIncludeVar names the members of a caller's baggage that get into
// anfra, recorded as the caller's ids and sent on to its sidecars: keys, or
// patterns with * and ?, separated by commas, such as "tenant.id,user.*", or
// NoBaggage (AllowedBaggage).
const BaggageIncludeVar = "ANFRA_EXPERIMENTAL_TRACE_BAGGAGE_INCLUDE"

// NoBaggage is BaggageIncludeVar letting no baggage in at all. Empty can't
// say it: an empty variable is an unset one, which is the default.
const NoBaggage = "none"

// DefaultBaggageInclude is what BaggageIncludeVar is unless set, while agent
// tracing is on: the caller's session alone. While it is off, the default lets
// no baggage in.
var DefaultBaggageInclude = []string{"gen_ai.conversation.id"}

// maxBaggagePatterns bounds BaggageIncludeVar.
const maxBaggagePatterns = 16

// DefaultPayloadLimit is the payload limit unless PayloadLimitVar says
// otherwise: 16 KiB.
const DefaultPayloadLimit = 16 << 10

// Settings say whether observability is on, whether spans record the user's
// data, and how much of a payload. The zero Settings records none, so a host
// that embeds the engine and sets none records no user data; the CLI and serve
// resolve theirs (Resolve), which also keeps what set each (SetBy).
type Settings struct {
	enabled        bool
	data           bool
	payloadLimit   int
	baggageInclude []string // nil: the default (BaggageInclude)
	agentTracing   bool
	setBy          map[string]string // a setting's variable to the one that set it (SetBy)
}

// Defaults records no user data.
func Defaults() Settings { return Settings{} }

// NewSettings records the user's data when data is set, and limit bytes of
// each payload (0 or less: the default).
func NewSettings(data bool, limit int) Settings {
	return Settings{data: data, payloadLimit: limit}
}

// RecordsData reports whether spans record the user's data.
func (s Settings) RecordsData() bool { return s.data }

// PayloadLimit is how many bytes of each payload a span records.
func (s Settings) PayloadLimit() int {
	if s.payloadLimit > 0 {
		return s.payloadLimit
	}
	return DefaultPayloadLimit
}

// WithAgentTracing is s with agent tracing on or off (AgentTracingVar).
func (s Settings) WithAgentTracing(on bool) Settings {
	s.agentTracing = on
	return s
}

// AgentTracing reports whether a call names the agent's session and task it was
// made for. The zero Settings doesn't.
func (s Settings) AgentTracing() bool { return s.agentTracing }

// WithBaggageInclude is s letting in the members of a caller's baggage that
// patterns name (BaggageIncludeVar), instead of the default. Empty patterns let
// none in.
func (s Settings) WithBaggageInclude(patterns []string) Settings {
	s.baggageInclude = append([]string{}, patterns...)
	return s
}

// BaggageInclude is the patterns of the caller's baggage members that get in
// (AllowedBaggage): unless set, DefaultBaggageInclude with agent tracing on,
// none with it off.
func (s Settings) BaggageInclude() []string {
	if s.baggageInclude == nil && s.agentTracing {
		return DefaultBaggageInclude
	}
	return s.baggageInclude
}

// Enabled reports whether observability was turned on (EnabledVar). It decides
// what the CLI exports, at start; a span records the same either way.
func (s Settings) Enabled() bool { return s.enabled }

// SetBy is the variable that set the setting variable names, such as DataVar:
// itself, or EnabledVar for agent tracing that is off because observability is.
// "" is the default, or a setting a host made in code, not by Resolve.
func (s Settings) SetBy(variable string) string { return s.setBy[variable] }

// Resolve reads the settings from getenv (os.Getenv): EnabledVar, off unless 1,
// DataVar, on unless 0, PayloadLimitVar, AgentTracingVar, off unless both it and
// EnabledVar are 1, and BaggageIncludeVar. A value it doesn't take is refused
// (InvalidSettingError), naming the variable.
func Resolve(getenv func(string) string) (Settings, error) {
	settings := Settings{data: true, setBy: map[string]string{}}
	switch value := getenv(EnabledVar); value {
	case "":
	case "0", "1":
		settings.enabled = value == "1"
		settings.setBy[EnabledVar] = EnabledVar
	default:
		return Settings{}, &InvalidSettingError{Name: EnabledVar, Value: value, Want: "1 or 0"}
	}
	switch value := getenv(DataVar); value {
	case "":
	case "0", "1":
		settings.data = value == "1"
		settings.setBy[DataVar] = DataVar
	default:
		return Settings{}, &InvalidSettingError{Name: DataVar, Value: value, Want: "1 or 0"}
	}
	if value := getenv(PayloadLimitVar); value != "" {
		limit, err := strconv.Atoi(value)
		if err != nil || limit <= 0 {
			return Settings{}, &InvalidSettingError{Name: PayloadLimitVar, Value: value, Want: "a number of bytes, more than 0"}
		}
		settings.payloadLimit = limit
		settings.setBy[PayloadLimitVar] = PayloadLimitVar
	}
	switch value := getenv(AgentTracingVar); value {
	case "":
	case "0", "1":
		settings.agentTracing = value == "1"
		settings.setBy[AgentTracingVar] = AgentTracingVar
	default:
		return Settings{}, &InvalidSettingError{Name: AgentTracingVar, Value: value, Want: "1 or 0"}
	}
	if !settings.enabled { // off, by what turned observability off
		settings.agentTracing = false
		settings.setBy[AgentTracingVar] = settings.setBy[EnabledVar]
	}
	if value, set := lookup(getenv, BaggageIncludeVar); set {
		patterns := []string{}
		if strings.TrimSpace(value) != NoBaggage {
			var err error
			if patterns, err = parseBaggageInclude(value); err != nil {
				return Settings{}, &InvalidSettingError{Name: BaggageIncludeVar, Value: value,
					Want: fmt.Sprintf("%q, or at most %d keys or patterns, such as tenant.id,user.*, separated by commas", NoBaggage, maxBaggagePatterns)}
			}
		}
		settings.baggageInclude = patterns
		settings.setBy[BaggageIncludeVar] = BaggageIncludeVar
	}
	return settings, nil
}

// lookup is getenv's value for name, and whether it is set: getenv gives ""
// for a variable that isn't, so a value that is only spaces counts as unset.
func lookup(getenv func(string) string, name string) (string, bool) {
	value := getenv(name)
	return value, strings.TrimSpace(value) != ""
}

// parseBaggageInclude is BaggageIncludeVar's patterns.
func parseBaggageInclude(value string) ([]string, error) {
	var patterns []string
	for pattern := range strings.SplitSeq(value, ",") {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		if _, err := path.Match(pattern, ""); err != nil || strings.ContainsAny(pattern, "/[]\\ ") || pattern == NoBaggage {
			return nil, fmt.Errorf("pattern %q", pattern)
		}
		patterns = append(patterns, pattern)
	}
	if len(patterns) == 0 || len(patterns) > maxBaggagePatterns {
		return nil, fmt.Errorf("%d patterns", len(patterns))
	}
	return patterns, nil
}

// SidecarEnv is settings as the variable a spawned sidecar reads: H_OTEL_DATA=1 or 0.
func SidecarEnv(settings Settings) []string {
	if settings.RecordsData() {
		return []string{SidecarVar + "=1"}
	}
	return []string{SidecarVar + "=0"}
}

// InvalidSettingError is a telemetry setting set to a value it doesn't take.
type InvalidSettingError struct {
	Name  string // the variable, ANFRA_EXPERIMENTAL_TRACE_DATA
	Value string // what it is set to
	Want  string // what it takes
}

func (e *InvalidSettingError) Error() string {
	return fmt.Sprintf("%s must be %s, not %q", e.Name, e.Want, e.Value)
}

type settingsKey struct{}

// WithSettings is ctx with settings, for every span started in it: the host's for the
// call (docs/designs/observability.md). A span started without them follows the
// settings its span processor was given (NewSpanDataRedactor).
func WithSettings(ctx context.Context, settings Settings) context.Context {
	return context.WithValue(ctx, settingsKey{}, settings)
}

// SettingsFrom is what WithSettings put in ctx, and whether it put any.
func SettingsFrom(ctx context.Context) (Settings, bool) {
	settings, ok := ctx.Value(settingsKey{}).(Settings)
	return settings, ok
}

// SettingsOf is ctx's settings, or the defaults.
func SettingsOf(ctx context.Context) Settings {
	settings, _ := SettingsFrom(ctx)
	return settings
}
