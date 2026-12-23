package observability

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/telemetry"
)

// repoWith is a repo whose settings files hold local and shared: "" is no file.
func repoWith(t *testing.T, local, shared string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".anfra"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"config.local.yml": local, "config.yml": shared} {
		if content == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, ".anfra", name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// clearEnv unsets every variable ReadSettings reads, restoring them after.
func clearEnv(t *testing.T) {
	t.Helper()
	t.Setenv("ANFRA_HOME", t.TempDir()) // no decision made
	names := []string{"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_SDK_DISABLED"}
	for _, s := range knownSettings {
		names = append(names, s.variable)
	}
	for _, n := range names {
		t.Setenv(n, "")
		_ = os.Unsetenv(n)
	}
}

// Each setting stands for its variable, and says where it came from; the file's
// other settings are left alone. anfra's own environment doesn't change: every
// program it starts would get it, headers' keys included.
func TestReadSettingsReadsEachAndSetsNoVariable(t *testing.T) {
	clearEnv(t)
	dir := repoWith(t, `aql: {compiler: {version: v2}}
experimental:
  observability:
    enabled: true
    endpoint: https://otel.example.com
    headers:
      x-api-key: a b,c=d
      x-team: data
    data: false
    agent_tracing: true
    payload_limit: 100
    baggage_include: [tenant.id, user.*]
`, "")
	decide(t, dir, true)
	before := os.Environ()
	got, err := ReadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	if after := os.Environ(); !slices.Equal(after, before) {
		t.Errorf("the environment changed:\n got %q\nwant %q", after, before)
	}
	if len(got.fromFiles) != len(knownSettings) {
		t.Errorf("read %v, want all %d", got.fromFiles, len(knownSettings))
	}
	for name, want := range map[string]string{
		"ANFRA_EXPERIMENTAL_OBSERVABILITY":         "1",
		"OTEL_EXPORTER_OTLP_ENDPOINT":              "https://otel.example.com",
		"OTEL_EXPORTER_OTLP_HEADERS":               "x-api-key=a%20b%2Cc=d,x-team=data",
		"ANFRA_EXPERIMENTAL_TRACE_DATA":            "0",
		"ANFRA_EXPERIMENTAL_AGENT_TRACING":         "1",
		"ANFRA_EXPERIMENTAL_TRACE_PAYLOAD_LIMIT":   "100",
		"ANFRA_EXPERIMENTAL_TRACE_BAGGAGE_INCLUDE": "tenant.id,user.*",
	} {
		if v := got.Getenv(name); v != want {
			t.Errorf("%s = %q, want %q", name, v, want)
		}
	}
	if d := got.Describe("OTEL_EXPORTER_OTLP_ENDPOINT"); d != "experimental.observability.endpoint in .anfra/config.local.yml" {
		t.Errorf("Describe = %q", d)
	}
	if s, ok := got.Origin("ANFRA_EXPERIMENTAL_TRACE_DATA"); !ok || s != (Source{"experimental.observability.data", File, 9}) {
		t.Errorf("Origin = %+v, %v", s, ok)
	}
}

// The environment wins, setting by setting.
func TestTheEnvironmentWins(t *testing.T) {
	clearEnv(t)
	t.Setenv("ANFRA_EXPERIMENTAL_TRACE_DATA", "0")
	s, err := ReadSettings(repoWith(t, "experimental: {observability: {data: true, payload_limit: 100}}\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	if v, from := s.Getenv("ANFRA_EXPERIMENTAL_TRACE_DATA"), s.Describe("ANFRA_EXPERIMENTAL_TRACE_DATA"); v != "0" || from != "ANFRA_EXPERIMENTAL_TRACE_DATA" {
		t.Errorf("data = %q from %s, want the environment's", v, from)
	}
	if v := s.Getenv("ANFRA_EXPERIMENTAL_TRACE_PAYLOAD_LIMIT"); v != "100" {
		t.Errorf("payload limit = %q, want the file's", v)
	}
}

// What spans record comes from the files too, the environment winning, and each
// says which variable set it.
func TestReadSettingsResolvesWhatSpansRecord(t *testing.T) {
	clearEnv(t)
	t.Setenv(telemetry.PayloadLimitVar, "200")
	settings, err := ReadSettings(repoWith(t, "experimental: {observability: {enabled: true, data: false, payload_limit: 100}}\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	if !settings.Enabled() || settings.RecordsData() || settings.PayloadLimit() != 200 {
		t.Errorf("enabled %v, data %v, limit %d, want true, false, 200", settings.Enabled(), settings.RecordsData(), settings.PayloadLimit())
	}
	if source := settings.SetBy(telemetry.DataVar); source != telemetry.DataVar {
		t.Errorf("data set by %q, want %q", source, telemetry.DataVar)
	}
}

// In no repo, the environment's settings still apply, defaults included.
func TestEnvironmentSettings(t *testing.T) {
	clearEnv(t)
	t.Setenv(telemetry.EnabledVar, "1")
	if settings := EnvironmentSettings(); !settings.Enabled() || !settings.RecordsData() {
		t.Errorf("enabled %v, data %v, want both on", settings.Enabled(), settings.RecordsData())
	}
}

// A variable set to what it doesn't take isn't ReadSettings' to refuse, but
// envflag.Validate's. Until then, no user data is recorded.
func TestAWrongVariableLeavesDataOff(t *testing.T) {
	clearEnv(t)
	t.Setenv(telemetry.PayloadLimitVar, "lots")
	settings, err := ReadSettings(repoWith(t, "experimental: {observability: {data: true}}\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	if settings.RecordsData() {
		t.Error("data is on, want it off")
	}
}

// The file's headers can hold its endpoint's key, so they don't go to an
// endpoint the environment sets.
func TestHeadersStayWithTheFilesEndpoint(t *testing.T) {
	for _, name := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"} {
		clearEnv(t)
		t.Setenv(name, "https://other.example.com")
		s, err := ReadSettings(repoWith(t, "experimental:\n observability:\n  headers: {x-api-key: secret}\n  endpoint: https://otel.example.com\n", ""))
		if err != nil {
			t.Fatal(err)
		}
		if got := s.Getenv("OTEL_EXPORTER_OTLP_HEADERS"); got != "" {
			t.Errorf("with %s set, the headers are %q, want none", name, got)
		}
	}
}

// config.yml takes the same settings, and config.local.yml wins over it,
// setting by setting. Each says which file it came from.
func TestTheMembersFileWinsOverTheSharedOne(t *testing.T) {
	clearEnv(t)
	dir := repoWith(t,
		"experimental: {observability: {data: false}}\n",
		"experimental:\n observability:\n  endpoint: https://otel.example.com\n  headers: {x-team: data}\n  data: true\n  agent_tracing: true\n")
	decide(t, dir, true)
	s, err := ReadSettings(dir)
	if err != nil || s.HeadersSkipped {
		t.Fatalf("ReadSettings = %+v, %v", s, err)
	}
	for name, want := range map[string]struct{ value, from string }{
		"OTEL_EXPORTER_OTLP_ENDPOINT":      {"https://otel.example.com", "experimental.observability.endpoint in .anfra/config.yml"},
		"OTEL_EXPORTER_OTLP_HEADERS":       {"x-team=data", "experimental.observability.headers in .anfra/config.yml"},
		"ANFRA_EXPERIMENTAL_TRACE_DATA":    {"0", "experimental.observability.data in .anfra/config.local.yml"},
		"ANFRA_EXPERIMENTAL_AGENT_TRACING": {"1", "experimental.observability.agent_tracing in .anfra/config.yml"},
	} {
		if got, from := s.Getenv(name), s.Describe(name); got != want.value || from != want.from {
			t.Errorf("%s = %q from %s, want %q from %s", name, got, from, want.value, want.from)
		}
	}
}

// Headers in one file don't go to the other's endpoint. The member is told
// when theirs aren't sent.
func TestHeadersStayWithTheirOwnFilesEndpoint(t *testing.T) {
	const endpoint, headers = "experimental: {observability: {enabled: true, endpoint: \"https://otel.example.com\"}}\n", "experimental: {observability: {headers: {x-api-key: secret}}}\n"
	for _, tc := range []struct {
		name, local, shared string
		skipped             bool
	}{
		{"the member's headers, the shared endpoint", headers, endpoint, true},
		{"the shared headers, the member's endpoint", endpoint, headers, false},
	} {
		clearEnv(t)
		dir := repoWith(t, tc.local, tc.shared)
		if _, asks, _ := Requested(dir); asks {
			decide(t, dir, true)
		}
		s, err := ReadSettings(dir)
		if err != nil || s.HeadersSkipped != tc.skipped || s.Getenv("OTEL_EXPORTER_OTLP_HEADERS") != "" {
			t.Errorf("%s: ReadSettings = %+v, %v", tc.name, s, err)
		}
	}
}

// A wrong setting in config.yml is refused too, naming the file, and neither
// file's settings are read.
func TestAWrongSharedSettingIsRefused(t *testing.T) {
	clearEnv(t)
	s, err := ReadSettings(repoWith(t, "experimental: {observability: {data: false}}\n", "experimental: {observability: {endpont: x}}\n"))
	if err == nil || !strings.HasPrefix(err.Error(), ".anfra/config.yml line 1: experimental.observability.endpont") || len(s.fromFiles) > 0 {
		t.Errorf("ReadSettings = %+v, %v", s, err)
	}
}

// A setting that is wrong is refused, naming its line, and nothing is read. A
// header's value, which can be a key, isn't shown.
func TestAWrongSettingIsRefused(t *testing.T) {
	for _, tc := range []struct{ section, want string }{
		{"experimental: on", "line 1: experimental holds settings"},
		{"experimental: {observability: on}", "line 1: experimental.observability holds settings"},
		{"experimental: {observability: {data: true}}\nexperimental: {observability: {data: false}}", "line 2: experimental is set twice"},
		{"experimental:\n observability:\n  endpont: http://x:1", "line 3: experimental.observability.endpont isn't a setting. Did you mean endpoint?"},
		{"experimental:\n observability:\n  data: true\n  data: false", "line 4: experimental.observability.data is set twice"},
		{"experimental:\n observability:\n  endpoint:", "line 3: experimental.observability.endpoint has no value"},
		{"experimental:\n observability:\n  endpoint: localhost:4318", "line 3: experimental.observability.endpoint must be an http"},
		{"experimental:\n observability:\n  endpoint: https://a.example.com;reboot", "line 3: experimental.observability.endpoint must be an http"},
		{"experimental:\n observability:\n  endpoint: https://$(reboot)", "line 3: experimental.observability.endpoint must be an http"},
		{"experimental:\n observability:\n  headers: x-api-key=secret", "line 3: experimental.observability.headers must be headers"},
		{"experimental:\n observability:\n  headers: {x-api-key: [secret]}", "needs a one-line value for x-api-key"},
		{"experimental:\n observability:\n  headers: {\"a b\": secret}", "isn't a header's name"},
		{"experimental:\n observability:\n  data: 5", "line 3: experimental.observability.data must be true or false"},
		{"experimental:\n observability:\n  payload_limit: 0", "line 3: experimental.observability.payload_limit must be a number of bytes"},
		{"experimental:\n observability:\n  baggage_include: [a/b]", "line 3: experimental.observability.baggage_include must be a list"},
	} {
		clearEnv(t)
		s, err := ReadSettings(repoWith(t, tc.section+"\n", ""))
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: err = %v, want %q", tc.section, err, tc.want)
		}
		if len(s.fromFiles) > 0 {
			t.Errorf("%q: read %v", tc.section, s.fromFiles)
		}
	}
}

// Nothing to read is no error: no file, no section, an empty one, or a file
// that isn't YAML, which whatever reads the repo's settings refuses.
func TestNothingToRead(t *testing.T) {
	for _, local := range []string{"", "aql: {compiler: {version: v2}}\n", "experimental:\n observability:\n  # endpoint: x\n", "a: [\n"} {
		clearEnv(t)
		if s, err := ReadSettings(repoWith(t, local, "")); err != nil || len(s.fromFiles) > 0 {
			t.Errorf("%q: ReadSettings = %+v, %v", local, s, err)
		}
	}
	clearEnv(t)
	if s, err := ReadSettings(repoWith(t, "experimental: {observability: {baggage_include: []}}\n", "")); err != nil || s.Getenv("ANFRA_EXPERIMENTAL_TRACE_BAGGAGE_INCLUDE") != "none" {
		t.Errorf("an empty baggage_include should let none in: %v", err)
	}
}
