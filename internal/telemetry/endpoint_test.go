package telemetry

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"

	"github.com/holistics/anfra/internal/experimental/observability"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	sharedtelemetry "github.com/holistics/anfra/shared/telemetry"
)

// readSettings is the settings of the repo at dir.
func readSettings(t *testing.T, dir string) observability.Settings {
	t.Helper()
	s, err := observability.ReadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// loadSettings makes a repo whose config.local.yml is content, its endpoint
// allowed, and is its settings, as anfra reads them when it starts in the repo.
func loadSettings(t *testing.T, content string) observability.Settings {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".anfra"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(observability.File)), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANFRA_HOME", t.TempDir())
	if req, asks, err := observability.Requested(dir); err != nil {
		t.Fatal(err)
	} else if asks {
		if err := observability.Decide(dir, req, true); err != nil {
			t.Fatal(err)
		}
	}
	return readSettings(t, dir)
}

// The endpoint in the member's settings turns export on when the environment sets
// none, for the sidecars too, and says it came from the file.
func TestTheEndpointInTheMembersSettings(t *testing.T) {
	clearEnv(t)
	settings := loadSettings(t, "experimental: {observability: {endpoint: \"http://localhost:14318\"}}\n")
	if got := Current(settings); got.URL != "http://localhost:14318" || got.From != "experimental.observability.endpoint in .anfra/config.local.yml" {
		t.Errorf("Current = %+v", got)
	}
	setup(t, settings)
	env := sidecarEnv(settings)
	if got := env[anfranode.Name]["H_OTEL_INTERNAL_EXPORTER_URL"]; got != "http://localhost:14318" {
		t.Errorf("anfra-node's endpoint = %q", got)
	}
	canalExportsNothing(t, env)
	_, span := otel.Tracer("test").Start(context.Background(), "op")
	span.End()
	if !span.SpanContext().IsSampled() {
		t.Error("the endpoint in the file did not turn export on")
	}
}

// The environment wins over the member's settings.
func TestTheEnvironmentWinsOverTheMembersSettings(t *testing.T) {
	clearEnv(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://collector:4318")
	settings := loadSettings(t, "experimental: {observability: {endpoint: \"http://localhost:14318\"}}\n")
	if got := Current(settings); got.URL != "http://collector:4318" || got.From != "OTEL_EXPORTER_OTLP_ENDPOINT" {
		t.Errorf("Current = %+v, want the variable to win", got)
	}
}

// A collector that takes the connection and never answers costs a command its
// flush, and no more.
func TestACollectorThatHangsDoesNotHoldUpExit(t *testing.T) {
	clearEnv(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close() // held open, never answered
		}
	}()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://"+ln.Addr().String())
	shutdown, err := Setup(context.Background(), "anfra", "test", observability.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	_, span := otel.Tracer("test").Start(context.Background(), "op")
	span.End()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	_ = shutdown(ctx)
	if took := time.Since(start); took > exportTimeout+500*time.Millisecond {
		t.Errorf("shutdown took %v, want it bounded by the export timeout (%v)", took, exportTimeout)
	}
}

// On with nowhere to send, the user is told. Off, or with an endpoint, there is
// nothing to say.
func TestAWarningForNoEndpoint(t *testing.T) {
	on, err := sharedtelemetry.Resolve(func(name string) string { return map[string]string{sharedtelemetry.EnabledVar: "1"}[name] })
	if err != nil {
		t.Fatal(err)
	}
	if w := NoEndpointWarning(Destination{}, observability.Settings{Settings: on}); !strings.Contains(w, sharedtelemetry.EnabledVar) || !strings.Contains(w, "nothing is recorded") {
		t.Errorf("on: %q", w)
	}
	for name, w := range map[string]string{
		"off":                NoEndpointWarning(Destination{}, observability.Settings{}),
		"an endpoint":        NoEndpointWarning(Destination{URL: "http://localhost:4318"}, observability.Settings{Settings: on}),
		"the SDK turned off": NoEndpointWarning(Destination{From: "OTEL_SDK_DISABLED"}, observability.Settings{Settings: on}),
	} {
		if w != "" {
			t.Errorf("%s: %q", name, w)
		}
	}
}

func TestAWarningForGRPC(t *testing.T) {
	clearEnv(t)
	if w := ProtocolWarning(); w != "" {
		t.Errorf("unset: %q", w)
	}
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "grpc")
	if w := ProtocolWarning(); !strings.Contains(w, "OTEL_EXPORTER_OTLP_PROTOCOL=grpc") {
		t.Errorf("grpc: %q", w)
	}
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "http/protobuf")
	if w := ProtocolWarning(); w != "" {
		t.Errorf("traces' own http/protobuf wins: %q", w)
	}
}

// A process keeps the endpoint it started with: Installed doesn't follow a
// change to the variables, so a server's failure hint names where it sends.
func TestInstalledIsReadOnce(t *testing.T) {
	clearEnv(t)
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:14318")
	setup(t, observability.Settings{})
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://localhost:24318")
	if got := Installed().URL; got != "http://localhost:14318" {
		t.Errorf("Installed = %q, want the endpoint the process started with", got)
	}
	if got := Current(observability.Settings{}).URL; got != "http://localhost:24318" {
		t.Errorf("Current = %q, want the variables as they are now", got)
	}
}

// A backend's key in the member's settings goes with each export, whatever
// characters it has (docs/usage/configs.md).
func TestHeadersInTheMembersSettingsGoWithEachExport(t *testing.T) {
	clearEnv(t)
	got, path := make(chan string, 1), make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case got <- r.Header.Get("X-Api-Key"):
			path <- r.URL.Path
		default:
		}
	}))
	defer srv.Close()
	settings := loadSettings(t, "experimental:\n observability:\n  endpoint: "+srv.URL+"/otlp\n  headers: {x-api-key: \"a b,c=d\"}\n")

	shutdown, err := Setup(context.Background(), "anfra", "test", settings)
	if err != nil {
		t.Fatal(err)
	}
	_, span := otel.Tracer("test").Start(context.Background(), "op")
	span.End()
	_ = shutdown(context.Background())
	if h := sidecarEnv(settings)[anfranode.Name]["OTEL_EXPORTER_OTLP_HEADERS"]; h != "x-api-key=a%20b%2Cc=d" {
		t.Errorf("anfra-node's headers = %q", h)
	}
	if h := os.Getenv("OTEL_EXPORTER_OTLP_HEADERS"); h != "" {
		t.Errorf("anfra's own environment holds the headers: %q", h)
	}
	select {
	case key := <-got:
		if key != "a b,c=d" {
			t.Errorf("X-Api-Key = %q, want the header as the file has it", key)
		}
		if p := <-path; p != "/otlp/v1/traces" {
			t.Errorf("exported to %s, want /v1/traces under the file's endpoint", p)
		}
	default:
		t.Fatal("nothing was exported")
	}
}

// Data on by default, with traces leaving the machine, is warned of, naming
// the host and how to choose; setting the switch, either way, stops it, and a
// loopback endpoint needs none.
func TestDataByDefaultIsWarnedOfForAnotherMachine(t *testing.T) {
	remote := Destination{URL: "https://otel.example.com", From: "OTEL_EXPORTER_OTLP_ENDPOINT"}
	codes := func(dest Destination, env map[string]string) []string {
		data, err := sharedtelemetry.Resolve(func(k string) string { return env[k] })
		if err != nil {
			t.Fatal(err)
		}
		var c []string
		for _, w := range GuardWarnings(dest, observability.Settings{Settings: data}) {
			c = append(c, w.Code)
			if w.Code == "data_by_default" && (!strings.Contains(w.Message, "otel.example.com") || !strings.Contains(w.Message, "ANFRA_EXPERIMENTAL_TRACE_DATA=0")) {
				t.Errorf("message = %q, want the host and the switch", w.Message)
			}
		}
		return c
	}
	if got := codes(remote, nil); !slices.Equal(got, []string{"data_by_default"}) {
		t.Errorf("by default, remote: %v", got)
	}
	for _, v := range []string{"0", "1"} {
		if got := codes(remote, map[string]string{"ANFRA_EXPERIMENTAL_TRACE_DATA": v}); len(got) != 0 {
			t.Errorf("set to %s, remote: %v, want none", v, got)
		}
	}
	if got := codes(Destination{URL: "http://localhost:4318", From: "OTEL_EXPORTER_OTLP_ENDPOINT"}, nil); len(got) != 0 {
		t.Errorf("by default, loopback: %v, want none", got)
	}
}

// Data the member's own settings turn on is their choice, so it isn't warned
// of. Plain http:// to another machine is, and nothing is for a loopback
// endpoint.
func TestGuardWarnings(t *testing.T) {
	clearEnv(t)
	t.Setenv("ANFRA_EXPERIMENTAL_TRACE_DATA", "")
	_ = os.Unsetenv("ANFRA_EXPERIMENTAL_TRACE_DATA") // unset, so the file sets it
	settings := loadSettings(t, "experimental: {observability: {data: true}}\n")
	codes := func(dest Destination) []string {
		var c []string
		for _, w := range GuardWarnings(dest, settings) {
			c = append(c, w.Code)
		}
		return c
	}
	if got := codes(Destination{URL: "http://localhost:4318", From: "OTEL_EXPORTER_OTLP_ENDPOINT"}); len(got) != 0 {
		t.Errorf("loopback: %v, want none", got)
	}
	if got := codes(Destination{URL: "https://otel.example.com", From: "experimental.observability.endpoint in .anfra/config.local.yml"}); len(got) != 0 {
		t.Errorf("https elsewhere: %v", got)
	}
	if got := codes(Destination{URL: "http://otel.example.com:4318", From: "OTEL_EXPORTER_OTLP_ENDPOINT"}); !slices.Equal(got, []string{"observability_unencrypted"}) {
		t.Errorf("http elsewhere: %v", got)
	}
	// The user's own network: the stack's collector on its Docker network, or
	// a private address.
	for _, u := range []string{"http://otel-collector:4318", "http://10.0.0.5:4318", "http://192.168.1.20:4318"} {
		for _, w := range GuardWarnings(Destination{URL: u, From: "OTEL_EXPORTER_OTLP_ENDPOINT"}, settings) {
			if w.Code == "observability_unencrypted" {
				t.Errorf("%s: %s, want no observability_unencrypted", u, w.Message)
			}
		}
	}
}

// An endpoint the member's settings set to another machine gets a hint to check
// it; one from the environment, or on this machine, doesn't.
func TestStatusHintsOnAnEndpointFromTheFile(t *testing.T) {
	clearEnv(t)
	settings := loadSettings(t, "experimental:\n observability:\n  endpoint: https://otel.example.com\n  data: false\n")
	dest := Current(settings)
	if h := strings.Join(dest.StatusHints(settings), ""); !strings.Contains(h, "otel.example.com") || !strings.Contains(h, "sets experimental.observability.endpoint on line 3") {
		t.Errorf("from the file, remote: hint = %q", h)
	}
	clearEnv(t)
	settings = loadSettings(t, "experimental:\n observability:\n  endpoint: http://localhost:4318\n  data: false\n")
	if h := Current(settings).StatusHints(settings); len(h) > 0 {
		t.Errorf("from the file, loopback: hint = %q, want none", h)
	}
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "https://other.example.com")
	if h := Current(settings).StatusHints(settings); len(h) > 0 {
		t.Errorf("from the environment: hint = %q, want none", h)
	}
}

// Data that config.yml turns on, for the environment's endpoint, is warned of on
// every command. An endpoint config.yml sets itself is one the user allowed, its
// data with it: only status says so.
func TestDataTheSharedFileTurnsOn(t *testing.T) {
	clearEnv(t)
	t.Setenv("ANFRA_HOME", t.TempDir())
	t.Setenv("ANFRA_EXPERIMENTAL_TRACE_DATA", "")
	_ = os.Unsetenv("ANFRA_EXPERIMENTAL_TRACE_DATA") // unset, so the file sets it
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".anfra"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".anfra", "config.yml"), []byte("experimental: {observability: {endpoint: \"https://otel.example.com\", data: true}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	req, asks, err := observability.Requested(dir)
	if err != nil || !asks {
		t.Fatalf("Requested = %v, %v", asks, err)
	}
	if err := observability.Decide(dir, req, true); err != nil {
		t.Fatal(err)
	}
	settings := readSettings(t, dir)
	dest := Current(settings)
	if w := GuardWarnings(dest, settings); len(w) > 0 {
		t.Errorf("allowed: warnings = %+v, want none", w)
	}
	w := GuardWarnings(Destination{URL: "https://otel.example.com", From: "OTEL_EXPORTER_OTLP_ENDPOINT"}, settings)
	if len(w) != 1 || w[0].Code != "data_from_config" || !strings.HasPrefix(w[0].Message, ".anfra/config.yml sets") || !strings.Contains(w[0].Message, "in .anfra/config.local.yml to false") {
		t.Errorf("warnings = %+v", w)
	}
	if h := strings.Join(dest.StatusHints(settings), ""); !strings.Contains(h, "because .anfra/config.yml sets experimental.observability.endpoint") {
		t.Errorf("hints = %q", h)
	}
}

// A key in the endpoint's URL never reaches what a person or an agent reads.
func TestRedactedHidesAKeyInTheURL(t *testing.T) {
	got := Destination{URL: "https://user:secret@otel.example.com/v1?api_key=secret2"}.Redacted() //nolint:gosec // G101: a made-up key, to see it hidden
	if strings.Contains(got, "secret") || !strings.Contains(got, "otel.example.com") {
		t.Errorf("Redacted = %q", got)
	}
}

// A host given as a number is an address, not a local name.
func TestANumberIsNotALocalName(t *testing.T) {
	for _, h := range []string{"3627732462", "0xd83ad5ae"} {
		if isLocalNetwork(h) {
			t.Errorf("isLocalNetwork(%q) = true", h)
		}
	}
	if !isLocalNetwork("otel-collector") {
		t.Error("isLocalNetwork(otel-collector) = false")
	}
}

// Data on, with traces leaving the machine, gets a hint naming what set it,
// from the environment as from the file; none for loopback, or with data off.
func TestStatusHintsOnData(t *testing.T) {
	clearEnv(t)
	t.Setenv("ANFRA_EXPERIMENTAL_TRACE_DATA", "1") // the environment's
	data, err := sharedtelemetry.Resolve(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	remote := Destination{URL: "https://otel.example.com", From: "OTEL_EXPORTER_OTLP_ENDPOINT"}
	if h := strings.Join(remote.StatusHints(observability.Settings{Settings: data}), ""); !strings.Contains(h, "ANFRA_EXPERIMENTAL_TRACE_DATA") || !strings.Contains(h, "otel.example.com") {
		t.Errorf("on, remote: hints = %q", h)
	}
	if h := (Destination{URL: "http://localhost:4318", From: "OTEL_EXPORTER_OTLP_ENDPOINT"}).StatusHints(observability.Settings{Settings: data}); len(h) > 0 {
		t.Errorf("on, loopback: hints = %q, want none", h)
	}
	t.Setenv("ANFRA_EXPERIMENTAL_TRACE_DATA", "0")
	if data, err = sharedtelemetry.Resolve(os.Getenv); err != nil {
		t.Fatal(err)
	}
	if h := remote.StatusHints(observability.Settings{Settings: data}); len(h) > 0 {
		t.Errorf("nothing on: hints = %q, want none", h)
	}
}
