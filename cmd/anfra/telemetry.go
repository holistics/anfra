package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/holistics/anfra/internal/agentsession"
	"github.com/holistics/anfra/internal/attribution"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/command/task"
	"github.com/holistics/anfra/internal/experimental/observability"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/telemetry"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/apptracing"
	"github.com/holistics/anfra/shared/logkit"
	sharedrepoconfig "github.com/holistics/anfra/shared/repoconfig"
	sharedtelemetry "github.com/holistics/anfra/shared/telemetry"
)

// tracerName names the tracer of the CLI's own spans: a command's root. The
// tracer is looked up when a span starts, so it is the provider installed then.
const tracerName = "github.com/holistics/anfra/cmd/anfra"

// untraced are the commands that get no root span: one that runs until it is
// stopped, whose span would end with the process, if ever. serve's requests
// are traces of their own, and so is each command a console runs. Neither is
// shell completion, which runs on every Tab.
var untraced = map[string]bool{
	"anfra serve":                              true,
	"anfra console":                            true,
	"anfra " + cobra.ShellCompRequestCmd:       true,
	"anfra " + cobra.ShellCompNoDescRequestCmd: true,
}

// traceCommands makes whichever command of root runs the root of its trace, a
// span named for its path (anfra query, anfra publish), core and CLI-only
// commands alike, so no command has to start one. It returns the function that
// ends that span with the run's error once the command is done: executed is
// the command cobra ran, or found and refused. A refusal before the command
// ran, of a flag or an argument, still gets its span, so a trace shows every
// call that failed.
//
// The repo the command runs in is named on that span and every span and log
// record under it, from the start (repoAttribution), so a CLI-only command's
// carry it too. The span records args, the command's arguments as given, when
// data is on (anfra.command.input).
func traceCommands(ctx context.Context, root *cobra.Command, args []string) (end func(executed *cobra.Command, err error)) {
	var span trace.Span
	start := func(ctx context.Context, cmd *cobra.Command) context.Context {
		if untraced[cmd.CommandPath()] {
			return ctx
		}
		ctx = sharedtelemetry.WithSettings(ctx, observabilitySettings.Settings)
		ctx = sharedtelemetry.WithAllowedBaggage(callerTrace(ctx, os.Getenv), observabilitySettings.Settings)
		if dir, err := os.Getwd(); err == nil {
			ctx = sharedtelemetry.WithLabels(ctx, repoAttribution(repo.Resolve(dir)))
		}
		if observabilitySettings.AgentTracing() {
			named := attribution.Fields{}
			maps.Copy(named, sessionAttribution(os.Getenv))
			tasks, _ := task.Fields(commandTask(cmd)) // checkTaskFlag refuses a malformed id
			maps.Copy(named, tasks)
			ctx = sharedtelemetry.WithPropagatedLabels(ctx, named, observabilitySettings.Settings)
		}
		ctx, span = otel.Tracer(tracerName).Start(ctx, cmd.CommandPath()) //nolint:spancheck // ended by end, once the command returns
		apptracing.SetAttributes(ctx, sharedtelemetry.Command.Is(true))
		ctx = sharedtelemetry.WithLabels(ctx, map[string]string{sharedtelemetry.CommandID.String(): span.SpanContext().SpanID().String()})
		apptracing.RecordPayload(ctx, sharedtelemetry.CommandInput, args)
		return ctx
	}
	pre := root.PersistentPreRunE
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error { //nolint:contextcheck // the command's own context, which cobra passes as cmd.Context()
		cmd.SetContext(start(cmd.Context(), cmd))
		if err := checkTaskFlag(cmd); err != nil {
			return err
		}
		if pre == nil {
			return nil
		}
		return pre(cmd, args)
	}
	return func(executed *cobra.Command, err error) {
		if span == nil && executed != nil && err != nil {
			start(ctx, executed)
		}
		if span == nil {
			return
		}
		defer span.End()
		spanCtx := trace.ContextWithSpan(ctx, span)
		code := exitCode(err)
		apptracing.SetAttributes(spanCtx, sharedtelemetry.ProcessExitCode.Is(code))
		if code == 0 {
			return
		}
		// OpenTelemetry's CLI spans: any exit but 0 is an error, with an error
		// status and error.type, whoever's fault it was. error.type is the
		// error's code; for an answer that says it failed, such as validate's
		// problems, which has none, the exit code. An op's span inside keeps the
		// server's rule: an error status only when the failure is anfra's.
		if _, rendered := errors.AsType[*exitCodeError](err); rendered {
			apptracing.SetAttributes(spanCtx, sharedtelemetry.ErrorType.Is(strconv.Itoa(code)))
			span.SetStatus(otelcodes.Error, fmt.Sprintf("exit code %d", code))
			return
		}
		// The code is the one the command answered, a forwarded command's the
		// server's, so the span says whose fault it was. Its message is
		// recorded as the data settings say, whoever's fault it was.
		resp := answered(err)
		apptracing.SetAttributes(spanCtx, sharedtelemetry.ErrorType.Is(resp.Code))
		sharedtelemetry.RecordError(span, observabilitySettings.Settings, err, false)
		span.SetStatus(otelcodes.Error, resp.Code)
	}
}

// sessionAttribution names the session a command runs in, found in its
// environment through getenv, on every span and log record of the command, so
// all of one session's calls are found together (internal/agentsession): the
// coding agent's own, with the agent's name, or else the one its launcher set.
// Nothing outside either. anfra
// serve is untraced, so never named: it outlives the session it was started in.
func sessionAttribution(getenv func(string) string) attribution.Fields {
	s, ok := agentsession.FromEnv(getenv)
	if !ok {
		return nil
	}
	return s.Fields()
}

// addTaskFlag puts --task on every command: the task a command is run for
// (internal/command/task).
func addTaskFlag(root *cobra.Command) {
	root.PersistentFlags().String(task.Flag, "", task.FlagUsage)
}

// commandTask is the --task cmd is run with, "" for none.
func commandTask(cmd *cobra.Command) string {
	f := cmd.Flags().Lookup(task.Flag)
	if f == nil {
		return ""
	}
	return strings.TrimSpace(f.Value.String())
}

// checkTaskFlag refuses a --task that isn't a task's id (task.Fields), so a
// typo fails at once instead of recording the command in no task.
func checkTaskFlag(cmd *cobra.Command) error {
	if _, err := task.Fields(commandTask(cmd)); err != nil {
		return flagViolated("--"+task.Flag, err.Error())
	}
	return nil
}

// mcpTask names the task an MCP tool call is made for, from its task
// argument, for apikit.MCP.CallArgs, and refuses an id that isn't a task's
// (task.Fields), as checkTaskFlag does. It names none while agent tracing is
// off.
func mcpTask(id string) (map[string]string, error) {
	fields, err := task.Fields(id)
	if err != nil {
		return nil, apperr.NewWith(apperr.ValidationFailed, err.Error(),
			apperr.Violate(apperr.Violation{Field: task.Flag, Code: "invalid", Message: err.Error()}))
	}
	if !observabilitySettings.AgentTracing() {
		return nil, nil
	}
	return fields, nil
}

// metaSession names the session of the agent that makes an MCP tool call, from
// the call's _meta (agentsession.FromMeta), for apikit.MCP.MetaCaller. It names
// none while agent tracing is off.
func metaSession(meta map[string]any) map[string]string {
	if !observabilitySettings.AgentTracing() {
		return nil
	}
	s, ok := agentsession.FromMeta(func(key string) string {
		v, _ := meta[key].(string)
		return v
	})
	if !ok {
		return nil
	}
	return s.Fields()
}

// callerTrace is ctx under the trace its caller passed in the environment, as
// TRACEPARENT and TRACESTATE (OpenTelemetry's environment carriers), such as
// the span of a coding agent's tool call: the command's span then goes under
// it. Read once, at the start.
func callerTrace(ctx context.Context, getenv func(string) string) context.Context {
	return otel.GetTextMapPropagator().Extract(ctx, envCarrier{getenv: getenv})
}

// envCarrier reads a trace from environment variables: a propagator's keys,
// uppercased. It never writes one: anfra changes no process-wide state for a
// command, and passes its trace on per call, in each request's headers.
type envCarrier struct {
	getenv func(string) string
}

func (c envCarrier) Get(key string) string { return c.getenv(strings.ToUpper(key)) }

func (envCarrier) Set(string, string) {}

func (envCarrier) Keys() []string { return []string{"TRACEPARENT", "TRACESTATE", "BAGGAGE"} }

// flushTimeout bounds how long exiting waits on the last spans: a collector that
// is down must not hold up a command that is done.
const flushTimeout = 2 * time.Second

// startTelemetry installs tracing, exported if observabilitySettings ask for it, and returns
// the function that flushes it. Telemetry never stops a command: a setup that
// fails is reported and the command runs untraced.
func startTelemetry(ctx context.Context) (flush func()) {
	shutdown, err := telemetry.Setup(ctx, "anfra", meta.Version, observabilitySettings)
	if err != nil {
		printWarning(os.Stderr, "observability_off", fmt.Sprintf("Observability is off: %v", err))
		return func() {}
	}
	if w := telemetry.ProtocolWarning(); w != "" && telemetry.Installed().URL != "" {
		printWarning(os.Stderr, "tracing_over_http", w)
	}
	if w := telemetry.NoEndpointWarning(telemetry.Installed(), observabilitySettings); w != "" && observabilitySettings.Unapproved == nil {
		printWarning(os.Stderr, "observability_no_endpoint", w)
	}
	for _, w := range telemetry.GuardWarnings(telemetry.Installed(), observabilitySettings) {
		printWarning(os.Stderr, w.Code, w.Message)
	}
	return func() {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), flushTimeout)
		defer cancel()
		_ = shutdown(flushCtx)
	}
}

// failureEvery is how often a failing export is logged: once for a command,
// and once in a while for a server, not on every batch.
const failureEvery = 10 * time.Minute

var lastFailure struct {
	sync.Mutex
	at time.Time
}

// reportTelemetryFailure logs an export's failure, unless one was logged less
// than failureEvery ago, saying what to do about it.
func reportTelemetryFailure(lg *slog.Logger, err error) {
	lastFailure.Lock()
	if !lastFailure.at.IsZero() && time.Since(lastFailure.at) < failureEvery {
		lastFailure.Unlock()
		return
	}
	lastFailure.at = time.Now()
	lastFailure.Unlock()

	// Installed, not Current: a server reports where it sends, as it started.
	dest := telemetry.Installed()
	hint := "Check that the observability stack or collector at " + dest.Redacted() + " is running, or set " + sharedtelemetry.EnabledVar + "=0 to turn observability off."
	lg.Warn("Observability failed", logkit.EventKey, eventObservabilityFailed, "error", err, "endpoint", dest.Redacted(), "hint", hint)
}

// observabilityInfo is where this process sends its traces, for status:
// as it started, which for a server can differ from what a new command would
// pick up.
func observabilityInfo() *command.ObservabilityInfo {
	dest := telemetry.Installed()
	enabled := &command.ObservabilitySwitch{On: observabilitySettings.Enabled(), SetBy: setBy(sharedtelemetry.EnabledVar)}
	data, limit := dataInfo()
	agents := &command.ObservabilityAgentTracing{On: observabilitySettings.AgentTracing(), SetBy: setBy(sharedtelemetry.AgentTracingVar)}
	bag := baggageInfo()
	if dest.URL == "" {
		// From is set only when OTEL_SDK_DISABLED turned observability off, which
		// would otherwise look the same as no endpoint at all.
		info := &command.ObservabilityInfo{State: command.ObservabilityOff, SetBy: dest.From, Enabled: enabled, Data: data, PayloadLimit: limit, AgentTracing: agents, Baggage: bag}
		switch w := telemetry.NoEndpointWarning(dest, observabilitySettings); {
		case dest.Disabled():
		case observabilitySettings.Unapproved != nil:
			info.Hints = []string{observabilitySettings.Unapproved.Notice()}
		case w != "":
			info.Hints = []string{w}
		case observabilitySettings.SetBy(sharedtelemetry.EnabledVar) == "" && endpointSet():
			info.Hints = []string{fmt.Sprintf("An endpoint is set, but observability is off, so nothing is sent. To turn it on, set %s=1 in the environment, or %s.enabled to true in %s.",
				sharedtelemetry.EnabledVar, sharedrepoconfig.ObservabilityKey, observability.File)}
		}
		return info
	}
	state := command.ObservabilityOn
	if !dest.Answering(300 * time.Millisecond) {
		state = command.ObservabilityFailing
	}
	info := &command.ObservabilityInfo{State: state, Endpoint: dest.Redacted(), SetBy: dest.From, Enabled: enabled, Data: data, PayloadLimit: limit, AgentTracing: agents, Baggage: bag}
	info.Hints = dest.StatusHints(observabilitySettings)
	return info
}

// endpointSet reports whether something set an endpoint, observability on or
// not: a variable, or a settings file, even one whose endpoint waits for
// approval.
func endpointSet() bool {
	if observabilitySettings.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" || os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") != "" {
		return true
	}
	dir, err := os.Getwd()
	if err != nil {
		return false
	}
	_, asks, err := observability.Requested(dir)
	return err == nil && asks
}

// dataInfo is whether the user's data is recorded, and how much of a payload, as
// status shows it.
func dataInfo() (*command.ObservabilityData, *command.ObservabilityLimit) {
	data := &command.ObservabilityData{On: observabilitySettings.RecordsData(), SetBy: setBy(sharedtelemetry.DataVar)}
	limit := &command.ObservabilityLimit{Value: observabilitySettings.PayloadLimit(), SetBy: setBy(sharedtelemetry.PayloadLimitVar)}
	return data, limit
}

// baggageInfo is the baggage observabilitySettings let in, as status shows it.
func baggageInfo() *command.ObservabilityBaggage {
	include := slices.Clone(observabilitySettings.BaggageInclude())
	if include == nil {
		include = []string{}
	}
	return &command.ObservabilityBaggage{Include: include, SetBy: setBy(sharedtelemetry.BaggageIncludeVar)}
}

// setBy is what set the setting variable names, as status names it: "default"
// for nothing, or else as observability.Settings.Describe says.
func setBy(variable string) string {
	source := observabilitySettings.SetBy(variable)
	if source == "" {
		return "default"
	}
	return observabilitySettings.Describe(source)
}

// traceSidecar traces each call to a sidecar, and carries the trace into it.
// Its span is sampled only when telemetry exports, but its ids always go along,
// so the sidecar's log records join this one's.
func traceSidecar(sidecar string, rt http.RoundTripper) http.RoundTripper {
	return otelhttp.NewTransport(rt, otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
		return sidecar + " " + r.Method + " " + r.URL.Path
	}))
}
