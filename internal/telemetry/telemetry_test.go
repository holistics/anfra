package telemetry

import (
	"context"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"github.com/holistics/anfra/internal/experimental/observability"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canallake"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	sharedtelemetry "github.com/holistics/anfra/shared/telemetry"
)

const (
	canalQueryEnv = "ANFRA_CANAL_QUERY_ENV_"
	canalLakeEnv  = "ANFRA_CANAL_LAKE_ENV_"
)

// clearEnv unsets every variable Setup reads but the switch, which it turns on,
// restoring them after the test.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		"OTEL_SDK_DISABLED", "OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_HEADERS", "OTEL_EXPORTER_OTLP_TRACES_HEADERS", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT",
		"H_OTEL_ENABLED", "H_OTEL_INTERNAL_EXPORTER_URL", "H_OTEL_TRACES_EXPORTER",
		"OTEL_EXPORTER_OTLP_PROTOCOL", "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL",
		"OTEL_EXPORTER_OTLP_TIMEOUT", "OTEL_EXPORTER_OTLP_TRACES_TIMEOUT", "OTEL_BSP_EXPORT_TIMEOUT",
		canalQueryEnv + "OTEL_EXPORTER_OTLP_ENDPOINT", canalQueryEnv + "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT",
		canalQueryEnv + "OTEL_EXPORTER_OTLP_PROTOCOL", canalQueryEnv + "OTEL_EXPORTER_OTLP_TRACES_PROTOCOL",
		canalQueryEnv + "OTEL_EXPORTER_OTLP_TIMEOUT", canalQueryEnv + "OTEL_METRICS_EXPORTER", canalQueryEnv + "OTEL_LOGS_EXPORTER",
		canalLakeEnv + "OTEL_EXPORTER_OTLP_ENDPOINT", canalLakeEnv + "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT",
	} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	t.Setenv("ANFRA_HOME", t.TempDir()) // no machine settings file
	t.Setenv(sharedtelemetry.EnabledVar, "1")
	before := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(before) })
}

func setup(t *testing.T, settings observability.Settings) bool {
	t.Helper()
	shutdown, err := Setup(context.Background(), "anfra", "test", settings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = shutdown(context.Background()) })
	_, installed := otel.GetTracerProvider().(*sdktrace.TracerProvider)
	return installed
}

// sidecarEnv is each sidecar's tracing variables, once Setup ran, with data off.
func sidecarEnv(settings observability.Settings) map[string]map[string]string {
	env := map[string]map[string]string{}
	for sidecar, vars := range SidecarTraceEnv(Installed(), settings) {
		env[sidecar] = map[string]string{}
		for _, kv := range vars {
			name, value, _ := strings.Cut(kv, "=")
			env[sidecar][name] = value
		}
	}
	return env
}

// Without an endpoint, spans still get ids, for the log, and pass them on, but
// are not sampled, so nothing is exported; anfra-node traces for its ids too,
// exporting nothing.
func TestIdsWithoutAnEndpoint(t *testing.T) {
	clearEnv(t)
	if !setup(t, observability.Settings{}) {
		t.Fatal("no tracer provider was installed with no endpoint set")
	}
	_, span := otel.Tracer("test").Start(context.Background(), "op")
	defer span.End()
	if sc := span.SpanContext(); !sc.IsValid() || sc.IsSampled() {
		t.Errorf("span context = %+v, want valid ids, not sampled", sc)
	}
	env := sidecarEnv(observability.Settings{})
	if got, want := env[anfranode.Name], map[string]string{"H_OTEL_ENABLED": "1", "H_OTEL_TRACES_EXPORTER": "none", "H_OTEL_DATA": "0"}; !maps.Equal(got, want) {
		t.Errorf("anfra-node's variables = %v, want %v", got, want)
	}
	canalExportsNothing(t, env)
}

// Without an endpoint, a caller's sampled trace samples nothing either: its
// spans keep the caller's trace id, for the log, but record nothing, so no
// work goes into what would never be exported, and the sidecars are told not
// to record (the flag they're sent is unsampled).
func TestACallersSampledTraceRecordsNothingWithoutAnEndpoint(t *testing.T) {
	clearEnv(t)
	setup(t, observability.Settings{})
	parent := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    trace.TraceID{1},
		SpanID:     trace.SpanID{1},
		TraceFlags: trace.FlagsSampled,
		Remote:     true,
	})
	_, span := otel.Tracer("test").Start(trace.ContextWithRemoteSpanContext(context.Background(), parent), "op")
	defer span.End()
	sc := span.SpanContext()
	if sc.TraceID() != parent.TraceID() || !sc.SpanID().IsValid() {
		t.Errorf("span context = %+v, want the caller's trace id and an id of its own", sc)
	}
	if span.IsRecording() || sc.IsSampled() {
		t.Errorf("recording %v, sampled %v; want neither", span.IsRecording(), sc.IsSampled())
	}
}

// An endpoint alone turns nothing on, here or in the sidecars: another tool may
// have set it.
func TestAnEndpointAloneExportsNothing(t *testing.T) {
	for _, value := range []string{"", "0"} {
		clearEnv(t)
		t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4318")
		t.Setenv(sharedtelemetry.EnabledVar, value)
		setup(t, observability.Settings{})
		_, span := otel.Tracer("test").Start(context.Background(), "op")
		span.End()
		if span.SpanContext().IsSampled() || !span.SpanContext().IsValid() || Installed().URL != "" {
			t.Errorf("%q: sampled %v, installed %+v; want ids and no export", value, span.SpanContext().IsSampled(), Installed())
		}
		env := sidecarEnv(observability.Settings{})
		if got := env[anfranode.Name]["H_OTEL_TRACES_EXPORTER"]; got != "none" {
			t.Errorf("%q: anfra-node's exporter = %q, want none", value, got)
		}
		canalExportsNothing(t, env)
	}
}

func TestOffWhenDisabled(t *testing.T) {
	clearEnv(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4318")
	t.Setenv("OTEL_SDK_DISABLED", "true")
	if setup(t, observability.Settings{}) {
		t.Fatal("a tracer provider was installed with OTEL_SDK_DISABLED=true")
	}
}

func TestExportsToTheEndpoint(t *testing.T) {
	cases := []struct{ name, env, value, node string }{
		{"base", "OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4318/", "http://localhost:4318"},
		{"traces", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "http://collector:4318/v1/traces", "http://collector:4318"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv(c.env, c.value)
			if !setup(t, observability.Settings{}) {
				t.Fatal("no tracer provider was installed")
			}
			env := sidecarEnv(observability.Settings{})
			if got, want := env[anfranode.Name], map[string]string{"H_OTEL_ENABLED": "1", "H_OTEL_INTERNAL_EXPORTER_URL": c.node, "H_OTEL_DATA": "0"}; !maps.Equal(got, want) {
				t.Errorf("anfra-node's variables = %v, want %v", got, want)
			}
			canalExportsNothing(t, env)
		})
	}
}

// canalExportsNothing checks canal-query and canal-lake are each given an
// empty endpoint, over the one they would inherit: the release anfra ships
// exports over gRPC, which the observability stack's OTLP/HTTP endpoint refuses.
func canalExportsNothing(t *testing.T, env map[string]map[string]string) {
	t.Helper()
	for _, sidecar := range []string{canalquery.Name, canallake.Name} {
		for _, name := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"} {
			if got, set := env[sidecar][name]; !set || got != "" {
				t.Errorf("%s's %s = %q (set %v), want it set empty", sidecar, name, got, set)
			}
		}
	}
}

// anfra-node set up in the environment is left as it is, but told the data
// setting.
func TestKeepsAnfraNodesOwnSettings(t *testing.T) {
	clearEnv(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4318")
	t.Setenv("H_OTEL_ENABLED", "0")
	setup(t, observability.Settings{})
	if got, want := sidecarEnv(observability.Settings{})[anfranode.Name], map[string]string{"H_OTEL_DATA": "0"}; !maps.Equal(got, want) {
		t.Errorf("anfra-node's variables = %v, want %v", got, want)
	}
}

// canal-query exporting over gRPC, set with its prefix, is left as it is,
// and canal-lake, without its own, still exports nothing.
func TestKeepsCanalQuerysOwnSettings(t *testing.T) {
	clearEnv(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4318")
	t.Setenv(canalQueryEnv+"OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:4317")
	setup(t, observability.Settings{})
	env := sidecarEnv(observability.Settings{})
	if got, want := env[canalquery.Name], map[string]string{"H_OTEL_DATA": "0"}; !maps.Equal(got, want) {
		t.Errorf("canal-query's variables = %v, want %v", got, want)
	}
	if got, set := env[canallake.Name]["OTEL_EXPORTER_OTLP_ENDPOINT"]; !set || got != "" {
		t.Errorf("canal-lake's endpoint = %q (set %v), want it set empty", got, set)
	}
}

// Every sidecar is told the data setting, even at its default, since one
// without it records everything as it is, and with tracing turned off.
func TestTheSidecarsAreToldTheDataSetting(t *testing.T) {
	clearEnv(t)
	for _, dest := range []Destination{{}, {From: "OTEL_SDK_DISABLED"}, {URL: "http://localhost:4318"}} {
		for _, on := range []bool{false, true} {
			want := map[bool]string{false: "H_OTEL_DATA=0", true: "H_OTEL_DATA=1"}[on]
			env := SidecarTraceEnv(dest, observability.Settings{Settings: sharedtelemetry.NewSettings(on, 0)})
			for _, sidecar := range []string{anfranode.Name, canalquery.Name, canallake.Name} {
				if !slices.Contains(env[sidecar], want) {
					t.Errorf("%+v: %s's variables = %q, want %s", dest, sidecar, env[sidecar], want)
				}
			}
		}
	}
}

// Setup, and what the sidecars are given, leave anfra's own environment as it
// was: every program anfra starts would get what it held.
func TestSetupSetsNoVariable(t *testing.T) {
	clearEnv(t)
	settings := loadSettings(t, "experimental: {observability: {endpoint: \"http://localhost:14318\", headers: {x-api-key: secret}}}\n")
	before := os.Environ()
	setup(t, settings)
	sidecarEnv(settings)
	if after := os.Environ(); !slices.Equal(after, before) {
		t.Errorf("the environment changed:\n got %q\nwant %q", after, before)
	}
}
