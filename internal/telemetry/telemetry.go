// Package telemetry installs OpenTelemetry for the anfra CLI and `anfra serve`:
// the global tracer provider and W3C propagation, which the spans anfra already
// makes (apptracing's per op, httpkit's per request) go to.
//
// Always on, for the ids it gives each span: log records carry them, so one
// request's records join across services (docs/designs/logs.md). Exported only
// when observability is on (sharedtelemetry.EnabledVar) and an endpoint is set. The rest
// is configured by the standard OTEL_* environment variables, which the SDK and
// its exporter read themselves: OTEL_EXPORTER_OTLP_ENDPOINT (or
// OTEL_EXPORTER_OTLP_TRACES_ENDPOINT) says where to, over OTLP/HTTP;
// OTEL_SERVICE_NAME and OTEL_RESOURCE_ATTRIBUTES label it; and
// OTEL_SDK_DISABLED=true turns it all off, ids included. While nothing is
// exported, nothing is sampled, even under a sampled caller's span: each span
// still has its ids, and passes them on (traceparent). While it exports, a span
// is sampled when it has no caller's, or when its caller's is.
//
// The repo's settings files stand for some of these variables, below the
// environment, so an agent's commands in the repo are traced with nothing set
// in their environment (observability.Settings). Setup gives those to the
// exporter, and SidecarTraceEnv to the sidecars: neither changes anfra's own
// environment.
//
// Exporting never holds up a command: each export gives up after
// exportTimeout, under the CLI's wait for its last spans on exit.
//
// A copy of anfra-cloud's shared/telemetry, trimmed to traces and over HTTP, as
// anfra-node exports: one collector endpoint serves both.
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0" // the SDK resource's own, so their schema URLs agree

	"github.com/holistics/anfra/internal/experimental/observability"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canallake"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	sharedtelemetry "github.com/holistics/anfra/shared/telemetry"
)

// exportTimeout bounds one export, retries included: under the CLI's wait for
// its last spans on exit (2 seconds), so a collector that is down costs a
// command no more than that. OTEL_EXPORTER_OTLP_TIMEOUT and
// OTEL_BSP_EXPORT_TIMEOUT change it.
const exportTimeout = 1500 * time.Millisecond

// Setup installs the tracer provider settings ask for, and returns the
// function that flushes and stops it; call it on the way out, with a deadline.
// On error nothing is installed.
//
// Every span this process exports records what settings say of the user's data
// (shared/telemetry), unless its context carries settings of its own.
func Setup(ctx context.Context, service, version string, settings observability.Settings) (shutdown func(context.Context) error, err error) {
	noop := func(context.Context) error { return nil }
	installed = Destination{} // until it is
	dest := Current(settings)
	if dest.Disabled() {
		installed = dest
		return noop, nil
	}
	exporting := dest.URL != ""
	expOpts, err := fileOptions(settings)
	if err != nil {
		return noop, err
	}
	if os.Getenv("OTEL_EXPORTER_OTLP_TIMEOUT") == "" && os.Getenv("OTEL_EXPORTER_OTLP_TRACES_TIMEOUT") == "" {
		expOpts = append(expOpts, otlptracehttp.WithTimeout(exportTimeout))
	}
	var bspOpts []sdktrace.BatchSpanProcessorOption
	if os.Getenv("OTEL_BSP_EXPORT_TIMEOUT") == "" {
		bspOpts = append(bspOpts, sdktrace.WithExportTimeout(exportTimeout))
	}

	// The caller's fields go on every span (shared/telemetry), before the batcher
	// takes it.
	// Exporting nothing samples nothing, even under a sampled caller's span:
	// spans still get ids, for log records.
	opts := []sdktrace.TracerProviderOption{
		sdktrace.WithSampler(sdktrace.NeverSample()),
		sdktrace.WithSpanProcessor(sharedtelemetry.SpanLabeler{}),
	}
	if exporting {
		res, err := newResource(ctx, service, version)
		if err != nil {
			return noop, err
		}
		exp, err := otlptracehttp.New(ctx, expOpts...)
		if err != nil {
			return noop, err
		}
		opts = []sdktrace.TracerProviderOption{
			sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.AlwaysSample())),
			sdktrace.WithResource(res),
			sdktrace.WithSpanProcessor(sharedtelemetry.SpanLabeler{}),
			sdktrace.WithSpanProcessor(sharedtelemetry.NewSpanDataRedactor(sdktrace.NewBatchSpanProcessor(exp, bspOpts...), settings.Settings)),
		}
	}
	tp := sdktrace.NewTracerProvider(opts...)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{}))
	installed = dest
	return tp.Shutdown, nil
}

// The variables a settings file's endpoint and headers stand for.
const (
	endpointVar = "OTEL_EXPORTER_OTLP_ENDPOINT"
	headersVar  = "OTEL_EXPORTER_OTLP_HEADERS"
)

// fileOptions are the endpoint and headers a settings file sets, for the
// exporter, which reads the environment's itself. An option wins over the
// environment, so there is none for what the environment sets, its own
// variable for traces included.
func fileOptions(settings observability.Settings) ([]otlptracehttp.Option, error) {
	var opts []otlptracehttp.Option
	if _, ok := settings.Origin(endpointVar); ok && os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == "" {
		endpoint, err := url.Parse(settings.Getenv(endpointVar))
		if err != nil {
			return nil, err
		}
		opts = append(opts, otlptracehttp.WithEndpointURL(endpoint.JoinPath("v1", "traces").String()))
	}
	if _, ok := settings.Origin(headersVar); ok && os.Getenv("OTEL_EXPORTER_OTLP_TRACES_HEADERS") == "" {
		headers := map[string]string{}
		for pair := range strings.SplitSeq(settings.Getenv(headersVar), ",") {
			name, escaped, _ := strings.Cut(pair, "=")
			value, err := url.PathUnescape(escaped)
			if err != nil {
				return nil, fmt.Errorf("the header %s: %w", name, err)
			}
			headers[name] = value
		}
		opts = append(opts, otlptracehttp.WithHeaders(headers))
	}
	return opts, nil
}

// SidecarTraceEnv is the tracing variables of each sidecar this process spawns,
// by the sidecar's name (sidecar.Config.TraceEnv), for traces that go to dest. A
// variable set with a sidecar's prefix (ANFRA_NODE_ENV_, ANFRA_CANAL_QUERY_ENV_)
// wins over these, for that sidecar alone.
//
// Each is told whether its spans record the user's data (H_OTEL_DATA), even at
// the default, since a sidecar without it records everything as it is.
func SidecarTraceEnv(dest Destination, settings observability.Settings) map[string][]string {
	records := sharedtelemetry.SidecarEnv(settings.Settings)
	return map[string][]string{
		anfranode.Name:  append(nodeEnv(dest, settings), records...),
		canalquery.Name: append(canalEnv(canalquery.EnvPrefix), records...),
		canallake.Name:  append(canalEnv(canallake.EnvPrefix), records...),
	}
}

// nodeEnv sets up tracing in anfra-node, unless the environment does already:
// always on, for the ids its log records carry, and exporting to the same
// collector when this process does, otherwise nothing
// (H_OTEL_TRACES_EXPORTER=none). Its h-otel reads its own variables, and takes
// the base URL, adding /v1/traces. It inherits the environment's headers, so it
// is given only a settings file's.
func nodeEnv(dest Destination, settings observability.Settings) []string {
	if dest.Disabled() || os.Getenv("H_OTEL_ENABLED") != "" {
		return nil
	}
	env := []string{"H_OTEL_ENABLED=1"}
	if dest.URL == "" {
		return append(env, "H_OTEL_TRACES_EXPORTER=none")
	}
	base := settings.Getenv(endpointVar)
	if base == "" {
		base = strings.TrimSuffix(strings.TrimSuffix(dest.URL, "/"), "/v1/traces")
	}
	env = append(env, "H_OTEL_INTERNAL_EXPORTER_URL="+strings.TrimSuffix(base, "/"))
	if _, ok := settings.Origin(headersVar); ok {
		env = append(env, headersVar+"="+settings.Getenv(headersVar))
	}
	return env
}

// canalEnv keeps canal-query or canal-lake, whichever prefix is for, from
// exporting, unless its own endpoint is set with its prefix. The release anfra
// ships (manifest.yml's anfra_canal) exports traces, metrics and logs over gRPC
// whenever OTEL_EXPORTER_OTLP_ENDPOINT is set, whatever its protocol and
// OTEL_<SIGNAL>_EXPORTER say, so at an OTLP/HTTP collector, as the observability
// stack is, it logs a failed export every few seconds. So each gets an empty
// endpoint, over the one it would inherit from anfra. A prefixed endpoint the
// user set, for a collector that takes gRPC on port 4317, is left as it is. A
// release that exports over OTLP/HTTP can be pointed at anfra's collector
// instead.
func canalEnv(prefix string) []string {
	if os.Getenv(prefix+endpointVar) != "" || os.Getenv(prefix+"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") != "" {
		return nil
	}
	return []string{endpointVar + "=", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT="}
}

// newResource describes this process. OTEL_SERVICE_NAME and
// OTEL_RESOURCE_ATTRIBUTES override what is set here (WithFromEnv comes last).
//
// Every process detail but its command line, which is the command's arguments:
// inputs, recorded only as they say (anfra.command.input).
func newResource(ctx context.Context, service, version string) (*resource.Resource, error) {
	described, err := resource.New(ctx,
		resource.WithTelemetrySDK(),
		resource.WithHost(),
		resource.WithProcessPID(),
		resource.WithProcessExecutableName(),
		resource.WithProcessExecutablePath(),
		resource.WithProcessOwner(),
		resource.WithProcessRuntimeName(),
		resource.WithProcessRuntimeVersion(),
		resource.WithProcessRuntimeDescription(),
		resource.WithAttributes(semconv.ServiceName(service), semconv.ServiceVersion(version)),
		resource.WithFromEnv(),
	)
	// A partial resource still describes the process: a host or process detail
	// that could not be read is not worth refusing to start over.
	if errors.Is(err, resource.ErrPartialResource) || errors.Is(err, resource.ErrSchemaURLConflict) {
		return described, nil
	}
	return described, err
}
