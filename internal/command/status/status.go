// Package status is the commands that report on anfra itself: version, and
// status of the warm server and its sidecars.
package status

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"golang.org/x/mod/semver"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/command/task"
	"github.com/holistics/anfra/internal/logging"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/internal/querycache"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/canallake"
	"github.com/holistics/anfra/internal/sidecar/canalquery"
	"github.com/holistics/anfra/shared/telemetry"
)

// Version prints the anfra version and, given the version of the anfra skills
// in use, compares both with the latest the host knows of, saying what to act
// on as hints (docs/designs/agent-setup.md). It reads only what the host
// cached: no network, no files.
var Version = command.Define(command.Def[VersionInput, VersionResult]{
	Name:  "version",
	Short: "Print the anfra version, and say when anfra or the anfra skills are behind",
	Long: "Print the anfra version, and say when anfra or the anfra skills are behind.\n\n" +
		"For this repo's server, and whether it is running, see `anfra status`.",
	ReadOnly: true,
	Check:    checkVersion,
	// No Needs: pure metadata, spawns nothing.
	Run: func(ctx context.Context, cc command.CommandContext, in VersionInput) (VersionResult, error) {
		return runVersion(ctx, cc, in, time.Now()), nil
	},
})

// SkillsUnknown is the skills arg when the version of the skills in use isn't
// known: a skill with no stamp, as copies from before the stamp have none.
const SkillsUnknown = "unknown"

// staleAfter is how old the host's check gets before the answer gives its date.
const staleAfter = 48 * time.Hour

func checkVersion(in VersionInput) error {
	if in.Skills != "" && in.Skills != SkillsUnknown && !validVersion(in.Skills) {
		return command.InvalidArg("skills", "invalid", fmt.Sprintf("%q is not a version such as 0.16.0, nor %s", in.Skills, SkillsUnknown))
	}
	return nil
}

func runVersion(ctx context.Context, cc command.CommandContext, in VersionInput, now time.Time) VersionResult {
	r := VersionResult{Version: meta.Version}
	if cc.Update != nil {
		r.Update = cc.Update()
	}
	if r.Update != nil && r.Update.Available {
		r.Hints = append(r.Hints, fmt.Sprintf("anfra %s is out: ask the user to run `anfra update`.", r.Update.Latest))
	}
	if in.Skills != "" {
		var known *command.SkillsInfo
		if cc.Skills != nil {
			known = cc.Skills()
		}
		r.Skills, r.Hints = compareSkills(in.Skills, known, now, r.Hints)
		r.Instructions = task.Instructions(ctx)
	}
	return r
}

// compareSkills compares the skills version in use with the latest known, and
// adds what to act on to hints. Latest is never older than the version in use:
// a newer one only means the check is old. So a program tells "behind" by the
// two differing, with no version comparison of its own.
func compareSkills(inUse string, known *command.SkillsInfo, now time.Time, hints []string) (*SkillsResult, []string) {
	s := &SkillsResult{}
	if inUse != SkillsUnknown {
		s.Version = inUse
	}
	if known == nil || known.Latest == "" {
		return s, append(hints, "The latest anfra skills version isn't known yet. Run `anfra update check` to check now.")
	}
	s.Latest = known.Latest
	if now.Sub(known.CheckedAt) > staleAfter {
		s.Checked = known.CheckedAt.Format(time.DateOnly)
	}
	switch {
	case inUse == SkillsUnknown:
		hints = append(hints, "To see which copies of the anfra skills are installed, and their versions, run `anfra agent setup check`.")
	case newer(inUse, s.Latest):
		s.Latest = inUse
	case inUse != s.Latest:
		hints = append(hints, fmt.Sprintf("anfra skills %s are behind the latest, %s: run `anfra agent setup --agent <your id>`.", inUse, s.Latest))
	}
	return s, hints
}

// validVersion reports whether v is a full version, 1.2.3, without a prefix:
// semver also takes 1.2, which Canonical fills in, and so tells apart.
func validVersion(v string) bool { return semver.Canonical("v"+v) == "v"+v }

func newer(a, b string) bool {
	return validVersion(a) && validVersion(b) && semver.Compare("v"+a, "v"+b) > 0
}

// Status reports the repo, and whether a warm server is running and its
// sidecars are healthy.
var Status = command.Define(command.Def[command.NoInput, StatusResult]{
	Name:  "status",
	Short: "Report the repo, and whether anfra serve is running and its sidecars are healthy",
	Long: "Report the repo, and whether `anfra serve` is running and its sidecars are healthy.\n\n" +
		"For this anfra's own version, and whether it is behind, see `anfra version`.",
	ReadOnly: true,
	// No Needs on purpose: status must NOT spawn sidecars. One-shot (no warm
	// server) then honestly reports not_running instead of starting the
	// sidecars just to declare them healthy.
	Run: func(ctx context.Context, cc command.CommandContext, _ command.NoInput) (StatusResult, error) {
		r := StatusResult{Repo: repoStatus(cc.Repo)}
		var sidecars map[string]sidecar.Supervised
		if cc.Server != nil {
			sidecars = cc.Server.Sidecars
		}
		r.Server = checkStatus(ctx, cc.Clients, sidecars)
		if s := cc.Server; s != nil {
			r.Server.URL, r.Server.InstanceID, r.Server.Version, r.Server.StartedAt = s.URL, s.InstanceID, s.Version, inSeconds(s.StartedAt)
		}
		if r.Server.State == StateDegraded && r.Repo.Logs != "" {
			r.Hints = append(r.Hints, "Run `anfra logs` to see why "+r.Server.Sidecars.failing()+" answering.")
		}
		r.Hints = append(r.Hints, r.Server.Sidecars.stoppedHints()...)
		r.Cache, r.Hints = cacheStatus(ctx, cc.QueryCache, r.Hints)
		r.Observability, r.Hints = observabilityOf(cc, r.Repo.Logs, r.Hints)
		return r, nil
	},
	Valid: func(r StatusResult) bool { return r.Server.State == StateHealthy },
})

// VersionInput is the version of the anfra skills in use, to compare.
type VersionInput struct {
	Skills string `json:"skills,omitempty" doc:"the version of the anfra skills in use, from the \"anfra skills <version>\" line that ends each skill, or \"unknown\" when a skill has none. With it, the result also says whether the skills are behind."`
}

func (VersionInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[VersionInput](s)
}

// VersionResult is the `version` result. The CLI prints its keys in
// alphabetical order, so skills' latest: comes before update's: the skills'
// session hook, which reads the first latest: line as anfra's, gets skills only
// when it passes --skills.
type VersionResult struct {
	Version string `json:"version"`
	// Update is the newest release the host knows of; absent when it does not
	// check for updates or has not checked yet.
	Update *command.UpdateInfo `json:"update,omitempty"`
	// Skills compares the skills version given with the latest; absent when
	// none was given.
	Skills *SkillsResult `json:"skills,omitempty"`
	// Hints are what to act on, for an agent to follow; absent when nothing is.
	Hints []string `json:"hints,omitempty"`
	// Instructions are apart from Hints because the skills' session hook passes
	// every hint on as something to tell the user, not to do. Only with the
	// skills version, which an agent gives at the start of its session.
	Instructions []string `json:"instructions,omitempty" doc:"what an agent does throughout its session, because of how this repo is set up. Given only with the skills version, and absent when there is nothing to do."`
}

// SkillsResult is the anfra skills in use against the latest known.
type SkillsResult struct {
	// Version is the skills version given; absent for unknown.
	Version string `json:"version,omitempty"`
	// Latest is the newest skills version known, never older than Version: they
	// differ only when Version is behind. Absent when none is known yet.
	Latest string `json:"latest,omitempty"`
	// Checked is the date of the host's last check, when it is more than two
	// days old.
	Checked string `json:"checked,omitempty"`
}

// StatusResult is the `status` result: the repo, and its warm server.
type StatusResult struct {
	Repo   RepoStatus   `json:"repo"`
	Server ServerStatus `json:"server"`
	// Cache is the repo's caches; absent when the host keeps none.
	Cache *CacheStatus `json:"cache,omitempty" doc:"the repo's caches, read without changing them. Absent when the server keeps none."`
	// Observability is where the command's anfra, the server's when one runs, records
	// each command's trace; absent when the host doesn't say.
	Observability *command.ObservabilityInfo `json:"observability,omitempty" pretty:"Observability (Experimental)"`
	// Hints are left to the host: the CLI adds its own, such as where to see
	// the repo's publishing.
	Hints []string `json:"hints,omitempty" doc:"what to do next, if any"`
}

// CacheStatus is the repo's caches.
type CacheStatus struct {
	Query querycache.Summary `json:"query" doc:"the query cache, which keeps queries' results"`
}

// cacheStatus is the host's caches, and hints with what to do about them added:
// none when the host keeps no query cache.
func cacheStatus(ctx context.Context, q querycache.Summarizer, hints []string) (*CacheStatus, []string) {
	if q == nil {
		return nil, hints
	}
	s := q.Summarize(ctx)
	if s.Hint != "" {
		hints = append(hints, s.Hint)
	}
	return &CacheStatus{Query: s}, hints
}

// RepoStatus is the repo the command runs on.
type RepoStatus struct {
	ID string `json:"id" doc:"the repo's id, which names its state folder: <ANFRA_HOME>/repos/<id>"`
	// Logs is the repo's log file; absent for a repo with no directory (a
	// managed repo), whose host keeps its logs.
	Logs string `json:"logs,omitempty" doc:"the repo's log file, which holds anfra's and its sidecars' logs, and which anfra logs shows. Absent for a managed repo."`
}

// ServerStatus is the warm server's state and, when it is running, where it is,
// its version and its sidecars' status.
type ServerStatus struct {
	State      State           `json:"state" enum:"healthy,degraded,not_running"`
	URL        string          `json:"url,omitempty"`
	InstanceID string          `json:"instance_id,omitempty"`
	Version    string          `json:"version,omitempty"`
	StartedAt  time.Time       `json:"started_at,omitzero" doc:"when the server started. The sidecars' restarts are counted from then."`
	Sidecars   *SidecarsStatus `json:"sidecars,omitempty"`
}

// SidecarsStatus is the status of each of the server's sidecars.
type SidecarsStatus struct {
	Node       NodeStatus    `json:"node" doc:"anfra-node, which compiles AML and AQL"`
	CanalQuery SidecarStatus `json:"canal-query" doc:"canal-query, which runs queries"`
	// CanalLake being down doesn't degrade the server: queries still run, uncached.
	CanalLake *SidecarStatus `json:"canal-lake,omitempty" doc:"canal-lake, which stores the query cache's results. Queries still run without it, uncached. Absent until a cached query first needs it."`
}

// SidecarStatus is a sidecar's health, and its restarts.
type SidecarStatus struct {
	Health string `json:"health" doc:"\"ok\" when the sidecar works. \"restarting\": it exited, and anfra is starting it again. \"stopped\": it exited, and anfra won't start it again, so it stays down until anfra serve is restarted. \"unavailable\": the server has no connection to it. Otherwise, the error it gave."`
	SidecarRestarts
}

// SidecarRestarts is how a sidecar that anfra runs has fared since the server
// started: zero if it never exited, and for one that anfra doesn't run.
type SidecarRestarts struct {
	Restarts int              `json:"restarts,omitzero" doc:"how many times anfra has tried to start the sidecar again since the server started, failed attempts included. Absent if it never exited."`
	LastExit *SidecarLastExit `json:"last_exit,omitempty" doc:"the last time the sidecar exited unexpectedly since the server started. Absent if it never did."`
}

// SidecarLastExit is when and how a sidecar last exited.
type SidecarLastExit struct {
	At       time.Time `json:"at"`
	ExitCode int       `json:"exit_code" doc:"the exit code of the sidecar's process. If a signal killed it, 128 plus the signal's number, such as 137 for SIGKILL, which often means that the machine ran out of memory."`
}

// NodeStatus is anfra-node's health, its restarts, and its pool of worker
// processes.
type NodeStatus struct {
	SidecarStatus
	Pool *NodePool `json:"pool,omitempty" doc:"anfra-node's pool of worker processes, which run its requests. Absent when anfra-node runs every request in its main process, or doesn't answer."`
}

// NodePool is anfra-node's pool of worker processes at one moment.
type NodePool struct {
	Status     string `json:"status" enum:"ready,stopping" doc:"ready, or stopping while the pool shuts down"`
	MaxWorkers int    `json:"max_workers" doc:"the most worker processes the pool runs. It starts one, and more as requests wait for a worker."`
	Workers    int    `json:"workers" doc:"the worker processes running"`
	Busy       int    `json:"busy" doc:"how many of the workers run a request"`
	Queued     int    `json:"queued" doc:"the requests waiting for a free worker"`
}

// observabilityOf is where the host records traces, and hints adding what to do
// when observability is failing: where to send them, and the log file, logs, that holds
// the failed exports (absent for a managed repo).
func observabilityOf(cc command.CommandContext, logs string, hints []string) (*command.ObservabilityInfo, []string) {
	if cc.Observability == nil {
		return nil, hints
	}
	t := cc.Observability()
	if t != nil && t.State == command.ObservabilityFailing {
		hint := fmt.Sprintf("Observability is failing: %s doesn't accept connections, so traces are lost. "+
			"Start the observability stack or collector there, or set %s=0 to turn observability off.", t.Endpoint, telemetry.EnabledVar)
		if logs != "" {
			hint += " Failed exports are logged in " + logs + "."
		}
		hints = append(hints, hint)
	}
	if t != nil {
		hints = append(hints, t.Hints...)
	}
	return t, hints
}

// State is the warm server's state.
type State string

const (
	// StateHealthy: the server is running, and every sidecar answers.
	StateHealthy State = "healthy"
	// StateDegraded: the server is running, and a sidecar does not answer.
	StateDegraded State = "degraded"
	// StateNotRunning: no warm server.
	StateNotRunning State = "not_running"
)

// failing names the sidecars that don't answer, with their verb: "anfra-node
// isn't", "canal-query isn't", or both "aren't".
func (s *SidecarsStatus) failing() string {
	var names []string
	if s.Node.Health != healthOK {
		names = append(names, "anfra-node")
	}
	if s.CanalQuery.Health != healthOK {
		names = append(names, "canal-query")
	}
	if len(names) == 2 {
		return strings.Join(names, " and ") + " aren't"
	}
	return strings.Join(names, "") + " isn't"
}

// stoppedHints say what to do about each sidecar that anfra won't start again.
func (s *SidecarsStatus) stoppedHints() []string {
	if s == nil {
		return nil
	}
	var hints []string
	for _, sc := range []struct {
		name   string
		status *SidecarStatus
	}{{anfranode.Name, &s.Node.SidecarStatus}, {canalquery.Name, &s.CanalQuery}, {canallake.Name, s.CanalLake}} {
		if sc.status != nil && sc.status.Health == string(sidecar.HealthStopped) {
			hints = append(hints, sc.name+" stays down until `anfra serve` is restarted. Fix what makes it exit first, or it will exit again.")
		}
	}
	return hints
}

// checkStatus reports the warm server's health. status spawns no sidecars, so in
// one-shot mode (no warm server) both clients are nil → not_running; under a
// warm server the clients are live and get health-checked. sidecars are the
// server's (command.ServerInfo.Sidecars).
func checkStatus(ctx context.Context, c command.Clients, sidecars map[string]sidecar.Supervised) ServerStatus {
	if c.Node == nil && c.CanalQuery == nil {
		return ServerStatus{State: StateNotRunning}
	}
	node := NodeStatus{SidecarStatus: SidecarStatus{Health: "unavailable"}}
	if c.Node != nil {
		node.SidecarStatus = sidecarStatus(sidecars[anfranode.Name], func() error {
			_, err := c.Node.Ping(ctx)
			return err
		})
		if node.Health == healthOK {
			node.Pool = nodePool(ctx, c.Node)
		}
	}
	canal := SidecarStatus{Health: "unavailable"}
	if c.CanalQuery != nil {
		canal = sidecarStatus(sidecars[canalquery.Name], func() error { return c.CanalQuery.Health(ctx) })
	}
	state := StateHealthy
	if node.Health != healthOK || canal.Health != healthOK {
		state = StateDegraded
	}
	s := &SidecarsStatus{Node: node, CanalQuery: canal}
	if lake := sidecars[canallake.Name]; lake != nil {
		if r, ok := lake.Status(); ok {
			s.CanalLake = &SidecarStatus{Health: string(r.Health), SidecarRestarts: restartsOf(r)}
		}
	}
	return ServerStatus{State: state, Sidecars: s}
}

const healthOK = string(sidecar.HealthOK)

// sidecarStatus is a sidecar's status, check being its health check. s is nil
// when the host says nothing of it.
func sidecarStatus(s sidecar.Supervised, check func() error) SidecarStatus {
	// Before the status: a check that fails because the sidecar just exited waits
	// for the exit to be known, so the status then says so.
	err := check()
	st := SidecarStatus{Health: healthOK}
	if err != nil {
		st.Health = err.Error()
	}
	if s == nil {
		return st
	}
	r, ok := s.Status()
	if !ok {
		return st
	}
	if r.Health != sidecar.HealthOK {
		st.Health = string(r.Health)
	}
	st.SidecarRestarts = restartsOf(r)
	return st
}

// inSeconds is t as status shows it: in UTC, without fractions of a second.
func inSeconds(t time.Time) time.Time { return t.UTC().Truncate(time.Second) }

func restartsOf(r sidecar.Status) SidecarRestarts {
	out := SidecarRestarts{Restarts: r.Restarts}
	if r.LastExit != nil {
		out.LastExit = &SidecarLastExit{At: inSeconds(r.LastExit.At), ExitCode: r.LastExit.Code}
	}
	return out
}

// nodePool is anfra-node's pool, or nil when it has none, or doesn't say: its
// health is Ping's to report.
func nodePool(ctx context.Context, n *anfranode.Client) *NodePool {
	info, err := n.Info(ctx)
	if err != nil || info.Pool == nil {
		return nil
	}
	p := info.Pool
	return &NodePool{Status: p.Status, MaxWorkers: p.MaxWorkers, Workers: p.Workers, Busy: p.Busy, Queued: p.Queued}
}

// repoStatus is r's id and, for a local repo, its log file.
func repoStatus(r repo.Repo) RepoStatus {
	s := RepoStatus{ID: r.ID()}
	if local, ok := r.Local(); ok {
		s.Logs = filepath.Join(local.LogsDir(), logging.FileName)
	}
	return s
}
