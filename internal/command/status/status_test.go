package status

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/querycache"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canallake"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/telemetry"
)

// status answers its verdict as state: not_running without a warm server,
// degraded when a sidecar does not answer, healthy when both do. Only healthy
// is valid.
func TestStatusState(t *testing.T) {
	canal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer canal.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer down.Close()

	for _, tc := range []struct {
		name    string
		clients command.Clients
		want    State
	}{
		{"no warm server", command.Clients{}, StateNotRunning},
		{"a sidecar not connected", command.Clients{CanalQuery: canalquery.NewClient(canal.URL, false)}, StateDegraded},
		{"a sidecar down", command.Clients{
			Node:       anfranode.NewClientHTTP(down.URL),
			CanalQuery: canalquery.NewClient(canal.URL, false),
		}, StateDegraded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := checkStatus(context.Background(), tc.clients, nil)
			if got.State != tc.want {
				t.Errorf("state = %s, want %s (%+v)", got.State, tc.want, got.Sidecars)
			}
		})
	}
	if valid, _ := Status.Valid(StatusResult{Server: ServerStatus{State: StateDegraded}}); valid {
		t.Error("degraded is valid")
	}
	if valid, _ := Status.Valid(StatusResult{Server: ServerStatus{State: StateHealthy}}); !valid {
		t.Error("healthy is invalid")
	}
}

// A degraded server's hint names the sidecars that don't answer, with their
// verb.
func TestFailingSidecars(t *testing.T) {
	for s, want := range map[SidecarsStatus]string{
		{Node: NodeStatus{SidecarStatus: SidecarStatus{Health: "down"}}, CanalQuery: SidecarStatus{Health: "ok"}}:          "anfra-node isn't",
		{Node: NodeStatus{SidecarStatus: SidecarStatus{Health: "ok"}}, CanalQuery: SidecarStatus{Health: "unavailable"}}:   "canal-query isn't",
		{Node: NodeStatus{SidecarStatus: SidecarStatus{Health: "down"}}, CanalQuery: SidecarStatus{Health: "unavailable"}}: "anfra-node and canal-query aren't",
	} {
		if got := s.failing(); got != want {
			t.Errorf("%+v: %q, want %q", s, got, want)
		}
	}
}

// supervised is a sidecar whose status is fixed; nil is one not started.
type supervised struct{ status *sidecar.Status }

func (s supervised) Status() (sidecar.Status, bool) {
	if s.status == nil {
		return sidecar.Status{}, false
	}
	return *s.status, true
}

// A sidecar's restarts show whether it is down or back, and a sidecar that is
// down says so rather than why its health check failed. canal-lake shows once
// started, and never degrades the server.
func TestSidecarRestarts(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"pong":true}}`)
	}))
	defer up.Close()
	at := time.Date(2026, 12, 24, 17, 37, 12, 345, time.FixedZone("", 7*3600))
	exit := &sidecar.Exit{At: at, Code: 137}
	exited := &SidecarLastExit{At: time.Date(2026, 12, 24, 10, 37, 12, 0, time.UTC), ExitCode: 137}
	ok := sidecar.Status{Health: sidecar.HealthOK}
	for _, tc := range []struct {
		name        string
		canal, lake *sidecar.Status
		want        SidecarStatus
		wantLake    *SidecarStatus
		state       State
		hint        string // the stopped hint's start; "" for none
	}{
		{"never exited", &ok, nil, SidecarStatus{Health: "ok"}, nil, StateHealthy, ""},
		{"one at a URL", nil, nil, SidecarStatus{Health: "ok"}, nil, StateHealthy, ""},
		{
			"back", &sidecar.Status{Health: sidecar.HealthOK, Restarts: 1, LastExit: exit}, &ok,
			SidecarStatus{Health: "ok", SidecarRestarts: SidecarRestarts{Restarts: 1, LastExit: exited}},
			&SidecarStatus{Health: "ok"}, StateHealthy, "",
		},
		{
			"restarting", &sidecar.Status{Health: sidecar.HealthRestarting, Restarts: 3, LastExit: exit}, nil,
			SidecarStatus{Health: "restarting", SidecarRestarts: SidecarRestarts{Restarts: 3, LastExit: exited}},
			nil, StateDegraded, "",
		},
		{"stopped", &sidecar.Status{Health: sidecar.HealthStopped}, nil, SidecarStatus{Health: "stopped"}, nil, StateDegraded, "canal-query stays down"},
		{"canal-lake stopped", &ok, &sidecar.Status{Health: sidecar.HealthStopped}, SidecarStatus{Health: "ok"}, &SidecarStatus{Health: "stopped"}, StateHealthy, "canal-lake stays down"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := checkStatus(t.Context(), command.Clients{Node: anfranode.NewClientHTTP(up.URL), CanalQuery: canalquery.NewClient(up.URL, false)},
				map[string]sidecar.Supervised{canalquery.Name: supervised{tc.canal}, canallake.Name: supervised{tc.lake}})
			if got.State != tc.state || !reflect.DeepEqual(got.Sidecars.CanalQuery, tc.want) || !reflect.DeepEqual(got.Sidecars.CanalLake, tc.wantLake) {
				t.Errorf("%s, canal-query %+v, canal-lake %+v", got.State, got.Sidecars.CanalQuery, got.Sidecars.CanalLake)
			}
			if raw, err := jsonkit.Marshal(got.Sidecars.CanalQuery); err != nil || strings.Contains(string(raw), "restarts") != (tc.want.Restarts > 0) {
				t.Errorf("canal-query as JSON: %s, %v, want restarts only if there were any", raw, err)
			}
			hints := got.Sidecars.stoppedHints()
			if (tc.hint == "") != (len(hints) == 0) || (tc.hint != "" && !strings.HasPrefix(hints[0], tc.hint)) {
				t.Errorf("hints %q, want %q", hints, tc.hint)
			}
		})
	}
}

// status reports anfra-node's pool as its info says, and none when info has no
// pool: anfra-node runs requests in its main process, or is from before the
// pool.
func TestNodePool(t *testing.T) {
	canal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer canal.Close()
	for _, tc := range []struct {
		name string
		info string
		want *NodePool
	}{
		{"a pool", `{"pid":1,"pool":{"status":"ready","maxWorkers":4,"workers":2,"busy":1,"queued":3}}`, &NodePool{Status: "ready", MaxWorkers: 4, Workers: 2, Busy: 1, Queued: 3}},
		{"no pool", `{"pid":1}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					ID     any    `json:"id"`
					Method string `json:"method"`
				}
				_ = jsonkit.UnmarshalRead(r.Body, &req)
				result := `{"pong":true}`
				if req.Method == "info" {
					result = tc.info
				}
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%v,"result":%s}`, req.ID, result)
			}))
			defer node.Close()
			got := checkStatus(context.Background(), command.Clients{
				Node:       anfranode.NewClientHTTP(node.URL),
				CanalQuery: canalquery.NewClient(canal.URL, false),
			}, nil)
			if got.State != StateHealthy {
				t.Fatalf("state = %s (%+v)", got.State, got.Sidecars)
			}
			if pool := got.Sidecars.Node.Pool; !reflect.DeepEqual(pool, tc.want) {
				t.Errorf("sidecars.node.pool = %+v, want %+v", pool, tc.want)
			}
		})
	}
}

// summarizer is a host's query cache, such as a platform's over its own store.
type summarizer querycache.Summary

func (s summarizer) Summarize(context.Context) querycache.Summary { return querycache.Summary(s) }

// The cache's state is whatever the host's summarizer says, its hint added to
// status's; a host with no query cache reports none.
func TestCacheStatus(t *testing.T) {
	ctx := context.Background()
	if got, hints := cacheStatus(ctx, nil, []string{"a"}); got != nil || len(hints) != 1 {
		t.Errorf("no query cache: %+v, %v", got, hints)
	}
	down := summarizer{State: querycache.StateUnavailable, Problem: "The database is down.", Hint: "Try again later."}
	got, hints := cacheStatus(ctx, down, []string{"a"})
	if got == nil || got.Query.State != querycache.StateUnavailable || got.Query.Store != "" ||
		len(hints) != 2 || hints[1] != "Try again later." {
		t.Errorf("a platform's cache: %+v, %v", got, hints)
	}
}

// compareSkills says what to act on, and never answers a latest older than the
// version in use, so a program tells "behind" by the two differing.
func TestCompareSkills(t *testing.T) {
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	fresh := &command.SkillsInfo{Latest: "0.16.0", CheckedAt: now.Add(-time.Hour)}
	for _, tc := range []struct {
		name  string
		inUse string
		known *command.SkillsInfo
		want  SkillsResult
		hint  string // a hint's start; "" for none
	}{
		{"current", "0.16.0", fresh, SkillsResult{Version: "0.16.0", Latest: "0.16.0"}, ""},
		{"a minor behind", "0.15.0", fresh, SkillsResult{Version: "0.15.0", Latest: "0.16.0"}, "anfra skills 0.15.0 are behind the latest, 0.16.0"},
		{"a patch behind", "0.15.9", &command.SkillsInfo{Latest: "0.15.10", CheckedAt: now}, SkillsResult{Version: "0.15.9", Latest: "0.15.10"}, "anfra skills 0.15.9 are behind the latest, 0.15.10"},
		{"newer than the check", "0.16.1", fresh, SkillsResult{Version: "0.16.1", Latest: "0.16.1"}, ""},
		{"nothing checked", "0.16.0", nil, SkillsResult{Version: "0.16.0"}, "The latest anfra skills version isn't known yet"},
		{"an old check", "0.16.0", &command.SkillsInfo{Latest: "0.16.0", CheckedAt: now.Add(-72 * time.Hour)}, SkillsResult{Version: "0.16.0", Latest: "0.16.0", Checked: "2026-10-27"}, ""},
		{"version unknown", SkillsUnknown, fresh, SkillsResult{Latest: "0.16.0"}, "To see which copies of the anfra skills are installed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, hints := compareSkills(tc.inUse, tc.known, now, nil)
			if *got != tc.want {
				t.Errorf("skills = %+v, want %+v", *got, tc.want)
			}
			switch {
			case tc.hint == "" && len(hints) > 0:
				t.Errorf("hints = %q, want none", hints)
			case tc.hint != "" && (len(hints) != 1 || !strings.HasPrefix(hints[0], tc.hint)):
				t.Errorf("hints = %q, want one starting %q", hints, tc.hint)
			}
		})
	}
}

// Without --skills, version answers as before, plus the hint when anfra is
// behind; with it, the skills too.
func TestVersionHints(t *testing.T) {
	now := time.Now()
	cc := command.CommandContext{
		Update: func() *command.UpdateInfo { return &command.UpdateInfo{Latest: "9.0.0", Available: true} },
		Skills: func() *command.SkillsInfo { return &command.SkillsInfo{Latest: "0.16.0", CheckedAt: now} },
	}
	plain := runVersion(t.Context(), cc, VersionInput{}, now)
	if plain.Skills != nil || len(plain.Hints) != 1 || plain.Hints[0] != "anfra 9.0.0 is out: ask the user to run `anfra update`." {
		t.Errorf("without --skills: %+v", plain)
	}
	both := runVersion(t.Context(), cc, VersionInput{Skills: "0.15.0"}, now)
	if both.Skills == nil || both.Skills.Latest != "0.16.0" || len(both.Hints) != 2 {
		t.Errorf("with --skills: %+v", both)
	}

	// A host that doesn't check (an embedding platform, a user who opted out).
	if r := runVersion(t.Context(), command.CommandContext{}, VersionInput{Skills: "0.15.0"}, now); r.Update != nil || r.Skills.Latest != "" {
		t.Errorf("no checks: %+v", r)
	}
}

// An agent is told to mark tasks only while they are recorded, and never as a
// hint, which the skills' session hook passes on as something to tell the user.
func TestVersionTellsAnAgentOfTasksOnlyWithAgentTracing(t *testing.T) {
	recording, span := sdktrace.NewTracerProvider().Tracer("t").Start(t.Context(), "op")
	defer span.End()
	with := func(ctx context.Context, on bool) context.Context {
		return telemetry.WithSettings(ctx, telemetry.Defaults().WithAgentTracing(on))
	}
	for _, tc := range []struct {
		name   string
		ctx    context.Context
		skills string
		want   bool
	}{
		{"agent tracing on", with(recording, true), "0.16.0", true},
		{"agent tracing off", with(recording, false), "0.16.0", false},
		{"observability off", with(t.Context(), true), "0.16.0", false},
		{"not an agent's check", with(recording, true), "", false},
	} {
		r := runVersion(tc.ctx, command.CommandContext{}, VersionInput{Skills: tc.skills}, time.Now())
		for _, command := range []string{"task start", "task note --task <id> --kind summary"} {
			if got := strings.Contains(strings.Join(r.Instructions, "\n"), command); got != tc.want {
				t.Errorf("%s: instructions %q, want %q in them: %v", tc.name, r.Instructions, command, tc.want)
			}
		}
		if strings.Contains(strings.Join(r.Hints, "\n"), "task start") {
			t.Errorf("%s: tasks are in the hints: %q", tc.name, r.Hints)
		}
	}
}

func TestVersionRefusesWhatIsntAVersion(t *testing.T) {
	for _, ok := range []string{"0.16.0", "1.0.0-rc.1", SkillsUnknown, ""} {
		if err := checkVersion(VersionInput{Skills: ok}); err != nil {
			t.Errorf("skills %q: %v", ok, err)
		}
	}
	for _, bad := range []string{"latest", "v0.16.0", "0.16", "none", "0.16.0 "} {
		if err := checkVersion(VersionInput{Skills: bad}); err == nil {
			t.Errorf("skills %q: no error", bad)
		}
	}
}

// Failing telemetry adds a hint: where traces go, how to turn it off, and the
// log file that holds the failed exports, when there is one. So does the host,
// with hints of its own about where traces go.
func TestTelemetryHints(t *testing.T) {
	for _, tc := range []struct {
		name  string
		info  command.ObservabilityInfo
		logs  string
		wants []string
	}{
		{name: "off", info: command.ObservabilityInfo{State: command.ObservabilityOff}},
		{name: "on", info: command.ObservabilityInfo{State: command.ObservabilityOn, Endpoint: "http://localhost:4318", SetBy: "OTEL_EXPORTER_OTLP_ENDPOINT"}},
		{
			name:  "the host's own",
			info:  command.ObservabilityInfo{State: command.ObservabilityOn, Endpoint: "https://otel.example.com", SetBy: "experimental.observability.endpoint in .anfra/config.local.yml", Hints: []string{"Traces go to otel.example.com"}},
			wants: []string{"Traces go to otel.example.com"},
		},
		{
			name: "failing", logs: "/home/u/.anfra/repos/r/logs/anfra.log",
			info:  command.ObservabilityInfo{State: command.ObservabilityFailing, Endpoint: "http://localhost:4318", SetBy: "OTEL_EXPORTER_OTLP_ENDPOINT"},
			wants: []string{"Observability is failing", "http://localhost:4318", "set ANFRA_EXPERIMENTAL_OBSERVABILITY=0", "logged in /home/u/.anfra/repos/r/logs/anfra.log"},
		},
		{
			name:  "failing, no log file",
			info:  command.ObservabilityInfo{State: command.ObservabilityFailing, Endpoint: "http://localhost:4318", SetBy: "OTEL_EXPORTER_OTLP_ENDPOINT"},
			wants: []string{"Observability is failing"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cc := command.CommandContext{Observability: func() *command.ObservabilityInfo { return &tc.info }}
			got, hints := observabilityOf(cc, tc.logs, nil)
			if got.State != tc.info.State {
				t.Errorf("state = %q, want %q", got.State, tc.info.State)
			}
			if len(tc.wants) == 0 {
				if len(hints) != 0 {
					t.Errorf("hints = %q, want none", hints)
				}
				return
			}
			if len(hints) != 1 {
				t.Fatalf("hints = %q, want one", hints)
			}
			for _, w := range tc.wants {
				if !strings.Contains(hints[0], w) {
					t.Errorf("hint %q lacks %q", hints[0], w)
				}
			}
			if tc.logs == "" && strings.Contains(hints[0], "logged in") {
				t.Errorf("hint %q names a log file, with none", hints[0])
			}
		})
	}
}
