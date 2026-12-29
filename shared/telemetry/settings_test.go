package telemetry_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/holistics/anfra/shared/telemetry"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// Data is on unless its switch is 0, and says what set it.
func TestResolveReadsTheSwitch(t *testing.T) {
	settings, err := telemetry.Resolve(env(map[string]string{"ANFRA_EXPERIMENTAL_TRACE_DATA": "1", "ANFRA_EXPERIMENTAL_TRACE_PAYLOAD_LIMIT": "100"}))
	if err != nil {
		t.Fatal(err)
	}
	if !settings.RecordsData() || settings.SetBy(telemetry.DataVar) != "ANFRA_EXPERIMENTAL_TRACE_DATA" {
		t.Errorf("data = %v, set by %q", settings.RecordsData(), settings.SetBy(telemetry.DataVar))
	}
	if settings.PayloadLimit() != 100 || settings.SetBy(telemetry.PayloadLimitVar) != telemetry.PayloadLimitVar {
		t.Errorf("limit = %d, set by %q", settings.PayloadLimit(), settings.SetBy(telemetry.PayloadLimitVar))
	}
	if got := telemetry.SidecarEnv(settings); !slices.Equal(got, []string{"H_OTEL_DATA=1"}) {
		t.Errorf("SidecarEnv = %v", got)
	}
	settings, _ = telemetry.Resolve(env(nil))
	if !settings.RecordsData() || settings.SetBy(telemetry.DataVar) != "" || !slices.Equal(telemetry.SidecarEnv(settings), []string{"H_OTEL_DATA=1"}) {
		t.Errorf("unset: data = %v, set by %q, want on by default", settings.RecordsData(), settings.SetBy(telemetry.DataVar))
	}
	if settings.PayloadLimit() != telemetry.DefaultPayloadLimit || settings.SetBy(telemetry.PayloadLimitVar) != "" {
		t.Errorf("unset: limit = %d, set by %q, want the default", settings.PayloadLimit(), settings.SetBy(telemetry.PayloadLimitVar))
	}
	settings, _ = telemetry.Resolve(env(map[string]string{"ANFRA_EXPERIMENTAL_TRACE_DATA": "0"}))
	if settings.RecordsData() || !slices.Equal(telemetry.SidecarEnv(settings), []string{"H_OTEL_DATA=0"}) {
		t.Errorf("0: data = %v, want off", settings.RecordsData())
	}
}

// Agent tracing is off unless its switch is 1, and says what set it. While it is
// off, the default lets no baggage in; keys the user lists still get in.
func TestAgentTracingIsOffByDefault(t *testing.T) {
	for value, want := range map[string]bool{"": false, "0": false, "1": true} {
		settings, err := telemetry.Resolve(env(map[string]string{telemetry.EnabledVar: "1", telemetry.AgentTracingVar: value}))
		if err != nil {
			t.Fatal(err)
		}
		if source := settings.SetBy(telemetry.AgentTracingVar); settings.AgentTracing() != want || (source != "") != (value != "") {
			t.Errorf("%q: %v, set by %q, want %v", value, settings.AgentTracing(), source, want)
		}
		if got := len(settings.BaggageInclude()) > 0; got != want {
			t.Errorf("%q: baggage let in %v", value, settings.BaggageInclude())
		}
	}
	settings, _ := telemetry.Resolve(env(map[string]string{telemetry.BaggageIncludeVar: "run.id"}))
	if got := settings.BaggageInclude(); !slices.Equal(got, []string{"run.id"}) {
		t.Errorf("listed keys, agent tracing off: %v", got)
	}
}

// Observability is off unless its switch is 1, and agent tracing with it, set
// by whatever turned observability off.
func TestObservabilityIsOffByDefault(t *testing.T) {
	for value, want := range map[string]bool{"": false, "0": false, "1": true} {
		settings, err := telemetry.Resolve(env(map[string]string{telemetry.EnabledVar: value, telemetry.AgentTracingVar: "1"}))
		if err != nil {
			t.Fatal(err)
		}
		source := settings.SetBy(telemetry.EnabledVar)
		if settings.Enabled() != want || (source != "") != (value != "") || settings.AgentTracing() != want {
			t.Errorf("%q: enabled %v, set by %q, agent tracing %v, want %v", value, settings.Enabled(), source, settings.AgentTracing(), want)
		}
		if got := settings.SetBy(telemetry.AgentTracingVar); !want && got != source {
			t.Errorf("%q: agent tracing set by %q, want %q, as observability", value, got, source)
		}
	}
}

// A value a setting doesn't take is refused, naming it: anything but 1 or 0
// for the switch, a payload limit that isn't a positive number.
func TestResolveRefusesWhatASettingDoesntTake(t *testing.T) {
	for name, value := range map[string]string{"ANFRA_EXPERIMENTAL_OBSERVABILITY": "true", "ANFRA_EXPERIMENTAL_TRACE_DATA": "raw", "ANFRA_EXPERIMENTAL_AGENT_TRACING": "on", "ANFRA_EXPERIMENTAL_TRACE_PAYLOAD_LIMIT": "0"} {
		_, err := telemetry.Resolve(env(map[string]string{name: value}))
		e, ok := errors.AsType[*telemetry.InvalidSettingError](err)
		if !ok || e.Name != name || e.Value != value {
			t.Errorf("%s=%s: err = %v, want it refused", name, value, err)
		}
	}
}

// The zero Settings, a host's that sets none, records no data.
func TestZeroSettingsRecordNoData(t *testing.T) {
	var s telemetry.Settings
	if s.RecordsData() || s.PayloadLimit() != telemetry.DefaultPayloadLimit {
		t.Errorf("data %v, limit %d", s.RecordsData(), s.PayloadLimit())
	}
}
