package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holistics/anfra/internal/appserve"
	"github.com/holistics/anfra/internal/envflag"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/usagestats"
	"github.com/holistics/anfra/shared/jsonkit"
	catalog "github.com/holistics/anfra/shared/usagestats"
)

// usageHome is a released anfra that records usage stats, in a home of its own
// and outside any repo. It counts the senders that would start.
func usageHome(t *testing.T) (home string, senders *int) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("ANFRA_HOME", home)
	for _, name := range []string{"CI", "DO_NOT_TRACK", "ANFRA_TRIGGER", "ANFRA_AGENT", envflag.NoUsageStats, envflag.UsageStatsLog, envflag.HintsPassedOn, envflag.Internal} {
		t.Setenv(name, "")
	}
	t.Setenv(envflag.NoUpdateNotifier, "1") // starts no background check
	version, url, start := meta.Version, usageStatsURL, startUsageSender
	t.Cleanup(func() { meta.Version, usageStatsURL, startUsageSender = version, url, start })
	meta.Version, usageStatsURL = "0.27.0", "https://usage.invalid/api/usage.record"
	n := 0
	startUsageSender = func() {
		if usageStats().ReadyToSend() {
			n++
		}
	}
	t.Chdir(t.TempDir())
	return home, &n
}

func anfra(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(t.Context(), args, &out, &errOut, runOptions{})
	return out.String(), errOut.String(), code
}

func waiting(t *testing.T) []catalog.Event {
	t.Helper()
	var events []catalog.Event
	for _, l := range usageStats().Waiting() {
		e, err := catalog.Parse([]byte(l))
		if err != nil {
			t.Fatalf("recorded what the catalog refuses: %v: %s", err, l)
		}
		events = append(events, e)
	}
	return events
}

// ran are the command.ran events waiting, their time left out.
func ran(t *testing.T) []catalog.CommandRanFields {
	t.Helper()
	var out []catalog.CommandRanFields
	for _, e := range waiting(t) {
		if e.Name != "command.ran" {
			continue
		}
		var f catalog.CommandRanFields
		if err := jsonkit.Unmarshal(e.Fields, &f); err != nil {
			t.Fatal(err)
		}
		f.DurationMS = 0
		out = append(out, f)
	}
	return out
}

func TestRunRecorded(t *testing.T) {
	_, senders := usageHome(t)
	t.Setenv("ANFRA_AGENT", "codex")
	for _, args := range [][]string{
		{"version"},
		{"status"},               // not healthy: a verdict
		{"query", "--nope"},      // refused
		{"secret-command"},       // unknown
		{"serve", "--addr", "x"}, // didn't start
		// Help, under a name of its own.
		{"version", "--help"}, {"help", "query", "compile"}, {"cache", "-h"}, {"--help"}, {"help"},
		// None of these is recorded.
		{"help", "nope"}, {"help", "usage-stats"}, {"usage-stats", "on", "--help"}, {"version", "--schema"}, {"completion", "zsh"}, {"usage-stats"}, {"usage-stats", "nope"}, {"--version"}, {}, {"cache"},
	} {
		anfra(t, args...)
	}
	want := []catalog.CommandRanFields{
		{Command: "version", Door: "cli", Outcome: "ok"},
		{Command: "status", Door: "cli", Outcome: "invalid"},
		{Command: "query", Door: "cli", Outcome: "error", ErrorCode: "invalid_request", ErrorScope: "client"},
		{Command: "other", Door: "cli", Outcome: "error", ErrorCode: "unknown_command", ErrorScope: "client"},
		{Command: "serve", Door: "cli", Outcome: "error", ErrorCode: "precondition_failed", ErrorScope: "user"},
		{Command: "help.version", Door: "cli", Outcome: "ok"},
		{Command: "help.query.compile", Door: "cli", Outcome: "ok"},
		{Command: "help.cache", Door: "cli", Outcome: "ok"},
		{Command: "help", Door: "cli", Outcome: "ok"},
		{Command: "help", Door: "cli", Outcome: "ok"},
	}
	if got := ran(t); !slices.Equal(got, want) {
		t.Errorf("recorded\n%+v\nwant\n%+v", got, want)
	}
	if e := waiting(t)[0]; e.Agent != "codex" || e.Trigger != "user" || e.AnfraVersion != "0.27.0" {
		t.Errorf("environment = %+v", e.Environment)
	}
	if *senders != 0 {
		t.Error("a sender started before the hour ended")
	}
}

func TestRunNotRecorded(t *testing.T) {
	for name, set := range map[string]func(t *testing.T){
		envflag.NoUsageStats: func(t *testing.T) { t.Setenv(envflag.NoUsageStats, "1") },
		"DO_NOT_TRACK":       func(t *testing.T) { t.Setenv("DO_NOT_TRACK", "1") },
		"off":                func(t *testing.T) { anfra(t, "usage-stats", "off") },
		"CI":                 func(t *testing.T) { t.Setenv("CI", "true") },
		"from source":        func(*testing.T) { meta.Version = "0.27.0+abc1234" },
		"no address":         func(*testing.T) { usageStatsURL = "" },
	} {
		t.Run(name, func(t *testing.T) {
			_, senders := usageHome(t)
			set(t)
			_, stderr, _ := anfra(t, "version")
			if n := len(waiting(t)); n != 0 || *senders != 0 || strings.Contains(stderr, "usage_stats") {
				t.Errorf("%d events, %d senders, stderr %q", n, *senders, stderr)
			}
		})
	}
}

// The log prints an event instead of recording it, whatever the mode.
func TestUsageStatsLog(t *testing.T) {
	usageHome(t)
	t.Setenv(envflag.UsageStatsLog, "1")
	t.Setenv(envflag.NoUsageStats, "1")
	_, stderr, _ := anfra(t, "version")
	if !strings.HasPrefix(stderr, "---\nusage_event:\n") || !strings.Contains(stderr, "name: command.ran") {
		t.Errorf("stderr = %q", stderr)
	}
	if len(waiting(t)) != 0 {
		t.Error("recorded too")
	}
}

// Only `anfra version` tells of usage stats, in a hint it gives once. All with
// ANFRA_NO_UPDATE_NOTIFIER=1 (usageHome), which is about updates only.
func TestUsageStatsHint(t *testing.T) {
	usageHome(t)
	hinted := func() bool {
		t.Helper()
		stdout, stderr, _ := anfra(t, "version")
		if !strings.Contains(stdout, "usage_stats:\n  mode: \"on\"\n") || stderr != "" {
			t.Fatalf("version: %q, %q", stdout, stderr)
		}
		return strings.Contains(stdout, "anfra usage-stats off")
	}
	if _, stderr, _ := anfra(t, "openapi"); stderr != "" {
		t.Errorf("another command says something: %q", stderr)
	}
	// A hook's run doesn't count, unless it passes the hints on.
	t.Setenv("ANFRA_TRIGGER", "hook")
	for range 2 {
		if !hinted() {
			t.Fatal("a hook that discards the hint used it up")
		}
	}
	t.Setenv(envflag.HintsPassedOn, "1")
	if !hinted() || hinted() {
		t.Error("not given once to a hook that passes it on")
	}

	usageHome(t)
	anfra(t, "version", "--help") // doesn't print it, so doesn't use it up
	if !hinted() || hinted() {
		t.Error("not given once outside a hook")
	}
}

func TestUsageStatsCommands(t *testing.T) {
	usageHome(t)
	anfra(t, "version")
	field := func(args ...string) string {
		t.Helper()
		out, stderr, code := anfra(t, append(args, "--json")...)
		if code != 0 {
			t.Fatalf("%q: %s", args, stderr)
		}
		return out
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"usage-stats"}, `"mode":"on","set_by":"default","waiting":1`},
		{[]string{"usage-stats", "on"}, `"mode":"on","set_by":"choice","waiting":0`},
		{[]string{"usage-stats", "show"}, `"fields":{"command":"version","door":"cli"`},
		{[]string{"usage-stats", "events"}, `"name":"app.opened"`},
		{[]string{"usage-stats", "id"}, usageStats().InstallID()},
		{[]string{"usage-stats", "off"}, `"mode":"off","set_by":"choice","waiting":0`},
	} {
		if got := field(tc.args...); !strings.Contains(got, tc.want) {
			t.Errorf("%q = %s, want %s in it", tc.args, got, tc.want)
		}
	}
	old := usageStats().InstallID()
	if got := field("usage-stats", "reset"); strings.Contains(got, old) || !strings.Contains(got, usageStats().InstallID()) {
		t.Errorf("reset = %s", got)
	}
	t.Setenv("DO_NOT_TRACK", "1")
	if got := field("usage-stats", "on"); !strings.Contains(got, "no effect for now") || !strings.Contains(got, `"mode":"off","set_by":"do_not_track"`) {
		t.Errorf("on under DO_NOT_TRACK = %s", got)
	}
	usageStatsURL = ""
	if got := field("usage-stats"); !strings.Contains(got, "no address") {
		t.Errorf("without an address = %s", got)
	}
}

func TestServerRecords(t *testing.T) {
	usageHome(t)
	h, _ := handler(t)
	do(h, "POST", "/api/core.version", "{}")
	do(h, "POST", "/api/core.version", `{"skills":"x"}`)
	do(h, "POST", "/api/core.query", `{"dataset":"d","query":"explore {}"}`, "Accept", "text/event-stream")
	do(h, "POST", "/api/core.version", "{}", noUsageStatsHeader, "1") // the CLI's, or the page's

	ts := httptest.NewServer(h)
	defer ts.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "codex-mcp-client", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for _, op := range []string{"core.version", "core.status"} {
		if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: op, Arguments: map[string]any{}}); err != nil {
			t.Fatal(err)
		}
	}

	got := ran(t)
	if len(got) != 5 {
		t.Fatalf("recorded %+v", got)
	}
	want := []catalog.CommandRanFields{
		{Command: "version", Door: "http", Outcome: "ok"},
		{Command: "version", Door: "http", Outcome: "error", ErrorCode: "validation_failed", ErrorScope: "user"},
		got[2],
		{Command: "version", Door: "mcp", Outcome: "ok"},
		{Command: "status", Door: "mcp", Outcome: "invalid"},
	}
	if !slices.Equal(got, want) || got[2].Command != "query" || got[2].Outcome != "error" {
		t.Errorf("recorded\n%+v\nwant\n%+v", got, want)
	}
	for i, e := range waiting(t) {
		agent := ""
		if i > 2 {
			agent = "codex"
		}
		if e.Agent != agent || e.Trigger != "" {
			t.Errorf("event %d: agent %q, trigger %q", i, e.Agent, e.Trigger)
		}
	}
}

func describedRepos(t *testing.T) []string {
	t.Helper()
	var fields []string
	for _, e := range waiting(t) {
		if e.Name == "repo.described" {
			fields = append(fields, string(e.Fields))
		}
	}
	return fields
}

// init's data source is a placeholder: the repo is described once the user has
// set their own.
func TestPlaceholderSourceIsNotDescribed(t *testing.T) {
	usageHome(t)
	if _, stderr, code := anfra(t, "init"); code != 0 {
		t.Fatal(stderr)
	}
	anfra(t, "version")
	if got := describedRepos(t); len(got) != 0 {
		t.Errorf("before the user set a data source: %q", got)
	}
	path := filepath.Join(".anfra", "data_sources.yml")
	older := "# Another version's comment.\ndata_sources:\n" + warehouseSource
	if err := os.WriteFile(path, []byte(older), 0o600); err != nil {
		t.Fatal(err)
	}
	anfra(t, "version")
	if got := describedRepos(t); len(got) != 0 {
		t.Errorf("with an older version's placeholder: %q", got)
	}
	mine := "data_sources:\n  warehouse:\n    type: snowflake\n"
	if err := os.WriteFile(path, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	anfra(t, "version")
	if got := describedRepos(t); len(got) != 1 || !strings.Contains(got[0], `"snowflake"`) {
		t.Errorf("after: %q", got)
	}
}

// The sender may run between a user's failures, which count toward the hint to
// set up the skills.
func TestSenderKeepsTheFailureStreak(t *testing.T) {
	home, _ := usageHome(t)
	streak := filepath.Join(home, "agents-failures.json")
	if err := os.WriteFile(streak, []byte(`{"failures":["2026-12-21T08:00:00Z"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	anfra(t, "__usage-send")
	if _, err := os.Stat(streak); err != nil {
		t.Errorf("after the sender: %v", err)
	}
	anfra(t, "version")
	if _, err := os.Stat(streak); !os.IsNotExist(err) {
		t.Errorf("after the user's command: %v", err)
	}
}

func TestHomeFolderIsNotARepo(t *testing.T) {
	usageHome(t)
	dir := t.TempDir()
	t.Setenv("ANFRA_HOME", filepath.Join(dir, ".anfra"))
	t.Chdir(dir)
	anfra(t, "version") // makes the folder
	anfra(t, "version")
	if got := describedRepos(t); len(got) != 0 {
		t.Errorf("described %q", got)
	}
}

// The console's own server, the only one with an idle timeout, isn't one the
// user started.
func TestServeStartedRecorded(t *testing.T) {
	sidecar := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer sidecar.Close()
	started := func(args ...string) (n int) {
		t.Helper()
		usageHome(t)
		t.Setenv("ANFRA_NODE_URL", sidecar.URL)
		t.Setenv("ANFRA_CANAL_QUERY_URL", sidecar.URL)
		if err := os.MkdirAll(".anfra", 0o700); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		dir, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		go func() { // it answers only after it has recorded that it started
			for ctx.Err() == nil {
				if _, ok := findServer(ctx, repo.Resolve(dir)); ok {
					cancel()
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
		var out, errOut bytes.Buffer
		if code := run(ctx, append([]string{"serve", "--addr", "127.0.0.1:0", "--no-apps"}, args...), &out, &errOut, runOptions{}); code != 0 {
			t.Fatalf("serve: %d, %s", code, errOut.String())
		}
		for _, e := range waiting(t) {
			if e.Name == "serve.started" {
				n++
			}
		}
		return n
	}
	if n := started(); n != 1 {
		t.Errorf("anfra serve: recorded %d times", n)
	}
	if n := started("--idle-timeout", "1h"); n != 0 {
		t.Errorf("the console's server: recorded %d times", n)
	}
}

// Turned off in the CLI's terminal alone, a command it forwards isn't recorded
// by the server either.
func TestForwardedNotRecordedByTheServer(t *testing.T) {
	usageHome(t)
	h, r := handler(t)
	var header string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/api/") {
			header = req.Header.Get(noUsageStatsHeader)
		}
		h.ServeHTTP(w, req)
	}))
	defer srv.Close()
	if err := writeRuntime(r, runtimeFile{URL: srv.URL, RepoID: r.ID, RepoDir: r.Dir, InstanceID: "i-1", Version: "0.27.0"}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(r.Dir)
	anfra(t, "query", "validate", "-d", "sales", "x")
	if header != "1" {
		t.Fatal("not forwarded, or not marked")
	}
	if got := ran(t); len(got) != 1 || got[0].Door != "cli" {
		t.Errorf("recorded %+v", got)
	}
}

func TestAppOpenedRecorded(t *testing.T) {
	usageHome(t)
	// No AppLogger: ANFRA_NO_APP_LOGS doesn't stop it.
	s := appserve.New(appserve.Options{RepoDir: t.TempDir(), OnOpened: recordAppOpened})
	req := httptest.NewRequest(http.MethodPost, "/appserve/opened", strings.NewReader("{}"))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if e := waiting(t); w.Code != http.StatusNoContent || len(e) != 1 || e[0].Name != "app.opened" {
		t.Errorf("%d, recorded %+v", w.Code, e)
	}
}

// Nothing of the user's is recorded: the repo's, its files', its data sources'
// and its queries' names and contents are markers, found nowhere in what's kept.
func TestNothingPrivateIsRecorded(t *testing.T) {
	const marker = "zqxprivate"
	home, _ := usageHome(t)
	t.Setenv("ANFRA_AGENT", marker)
	t.Setenv("ANFRA_NODE_BIN", filepath.Join(t.TempDir(), marker)) // no sidecar: its error names the path
	dir := filepath.Join(t.TempDir(), marker+"-repo")
	for path, content := range map[string]string{
		".anfra/data_sources.yml": "data_sources:\n  " + marker + "_db:\n    type: postgresql\n    connection: {host: " + marker + ".example.com, password: " + marker + "}\n" +
			"  other:\n    type: " + marker + "_type\n  unset:\n    type: ${" + marker + "}\n",
		"models/" + marker + ".model.aml": "Model " + marker + " {}",
		"apps/" + marker + ".html":        "<title>" + marker + "</title>",
	} {
		p := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	for _, args := range [][]string{
		{"validate"}, {"validate", marker + ".aml"}, {"query", "-d", marker, "select '" + marker + "'"}, {"query", "--lang", "sql", "--data-source", marker, "select " + marker},
		{"show", marker}, {marker}, {"--" + marker}, {"serve", "--restrict-to", marker}, {"auth", "login", "https://" + marker + ".invalid/o/x"}, {"version"},
	} {
		anfra(t, args...)
	}
	r := repo.Resolve(dir)
	describeRepo(os.Stderr, r, usagestats.ServerEnvironment()) // already described today
	h, _ := handler(t)
	do(h, "POST", "/api/core.show", `{"fqn":"`+marker+`"}`)

	var kept strings.Builder
	paths, _ := filepath.Glob(filepath.Join(home, "usage", "*"))
	spooled, _ := filepath.Glob(filepath.Join(home, "usage", "spool", "*"))
	for _, p := range append(paths, spooled...) {
		b, _ := os.ReadFile(p)
		kept.WriteString(p[len(home):] + string(b))
	}
	if strings.Contains(kept.String(), marker) {
		t.Errorf("recorded: %s", kept.String())
	}
	var described []string
	for _, e := range waiting(t) {
		if e.Name == "repo.described" {
			described = append(described, string(e.Fields))
		}
	}
	if len(described) != 1 || described[0] != `{"source_types":["other","postgresql"],"data_apps":1}` {
		t.Errorf("described %q", described)
	}
	if n := len(ran(t)); n != 11 {
		t.Errorf("%d commands recorded", n)
	}
}
