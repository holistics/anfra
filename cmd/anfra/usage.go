package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/internal/appserve"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/envflag"
	"github.com/holistics/anfra/internal/home"
	"github.com/holistics/anfra/internal/proc"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/usagestats"
	"github.com/holistics/anfra/shared/jsonkit"
	catalog "github.com/holistics/anfra/shared/usagestats"
)

// usageStatsURL is where usage stats are sent: an https URL. No setting or
// variable changes it, though a test build can set another with
// -X main.usageStatsURL. While it's empty, anfra records nothing.
var usageStatsURL = ""

func usageStats() *usagestats.Store { return usagestats.Open(usageStatsURL) }

// recordUsage records an event, or with ANFRA_USAGE_STATS_LOG=1 prints it to w
// instead. Best-effort: a failure loses the event.
func recordUsage[F any](w io.Writer, k catalog.Kind[F], env catalog.Environment, fields F) {
	logged := envflag.On(envflag.UsageStatsLog)
	s := usageStats()
	if !logged && !s.Records() {
		return
	}
	e, err := catalog.New(k, time.Now(), env, fields)
	if err != nil {
		return
	}
	if !logged {
		s.Record(e)
		return
	}
	b, err := jsonkit.Marshal(e)
	if err != nil {
		return
	}
	var doc yaml.Node
	if yaml.Unmarshal(b, &doc) != nil || len(doc.Content) == 0 {
		return
	}
	blockStyle(doc.Content[0])
	writeDoc(w, "usage_event", doc.Content[0])
}

// afterRun is what usage stats do once a command has written its output: record
// it, and send what's ready.
func afterRun(executed *cobra.Command, err error, took time.Duration, stderr io.Writer) {
	name := recordedName(executed, err)
	if name == "" {
		return
	}
	env := usagestats.ProcessEnvironment()
	recordUsage(stderr, catalog.CommandRan, env, commandRan(name, "cli", err, took))
	if dir := repoDirIfAny(); dir != "" {
		describeRepo(stderr, repo.Resolve(dir), env)
	}
	if err == nil {
		markUsageStatsHintSeen(name)
	}
	startUsageSender()
}

// commandRan is a command's event: err is how it failed, nil when it didn't.
func commandRan(name, door string, err error, took time.Duration) catalog.CommandRanFields {
	f := catalog.CommandRanFields{Command: name, Door: door, Outcome: "ok", DurationMS: took.Milliseconds()}
	if _, invalid := errors.AsType[*exitCodeError](err); invalid {
		f.Outcome = "invalid"
	} else if err != nil {
		resp, _ := errorResponse(err)
		f.Outcome, f.ErrorCode, f.ErrorScope = "error", resp.Code, string(resp.Scope)
	}
	return f
}

// recordedName is the name a run of executed, ending with err, is recorded
// under, "" when it isn't: the command's, or its help's when it printed that. One
// that printed its schema isn't, and a server that listened is serve.started's.
func recordedName(executed *cobra.Command, err error) string {
	if err == nil {
		if cmd := helpShown(executed); cmd != nil {
			return helpName(cmd)
		}
	}
	if usageStatsSkips(executed) {
		return ""
	}
	if err != nil { // a mistyped command's too, which ends on its parent
		if _, listened := errors.AsType[*serveStoppedError](err); listened {
			return ""
		}
		return dottedName(executed)
	}
	if !executed.Runnable() || executed.Name() == "serve" || output.schema {
		return ""
	}
	return dottedName(executed)
}

// helpShown is the command whose help a run of executed was asked for, with
// --help or as `anfra help <command>`; nil when it wasn't, or there's no such
// command.
func helpShown(executed *cobra.Command) *cobra.Command {
	if executed.Name() == "help" {
		cmd, _, err := executed.Root().Find(executed.Flags().Args())
		if err != nil {
			return nil
		}
		return cmd
	}
	if asked, _ := executed.Flags().GetBool("help"); asked {
		return executed
	}
	return nil
}

// helpName is the name that cmd's help is recorded under, apart from cmd's own
// runs: help.query.compile, or help for anfra's. "" when cmd is never recorded.
func helpName(cmd *cobra.Command) string {
	switch {
	case !cmd.HasParent():
		return "help"
	case usageStatsSkips(cmd):
		return ""
	}
	return "help." + dottedName(cmd)
}

// usageStatsCommand reports whether cmd is a command whose runs are recorded.
func usageStatsCommand(cmd *cobra.Command) bool {
	return cmd.HasParent() && cmd.Runnable() && !usageStatsSkips(cmd)
}

// usageStatsSkips reports whether cmd is one that's never recorded: usage-stats
// itself, cobra's own, or one that anfra runs itself.
func usageStatsSkips(cmd *cobra.Command) bool {
	top := cmd
	for top.HasParent() && top.Parent().HasParent() {
		top = top.Parent()
	}
	switch top.Name() {
	case "usage-stats", "help", "completion":
		return true
	}
	return strings.HasPrefix(cmd.Name(), "__")
}

// dottedName is a command's name as events have it: query.compile.
func dottedName(cmd *cobra.Command) string {
	return strings.ReplaceAll(strings.TrimPrefix(cmd.CommandPath(), cmd.Root().Name()+" "), " ", ".")
}

// describeRepo records what the repo holds, at most once a day. It reads its
// files only: no sidecar, and no compile.
func describeRepo(w io.Writer, r repo.Local, env catalog.Environment) {
	s := usageStats()
	logged := envflag.On(envflag.UsageStatsLog)
	if !logged && !s.Records() || isHome(r.ConfigDir) || usagestats.DescribedToday(r.DataDir) || hasPlaceholderSource(r) {
		return
	}
	fields := catalog.RepoDescribedFields{DataApps: int64(len(appPaths(appserve.Catalog(r.Dir))))}
	if f, err := datasource.Load(r); err == nil {
		fields.SourceTypes = f.Types()
	}
	recordUsage(w, catalog.RepoDescribed, env, fields)
	if !logged {
		usagestats.MarkDescribed(r.DataDir)
	}
}

// isHome reports whether a repo's config folder is really anfra's own, as it is
// in the user's home folder: both are named .anfra.
func isHome(configDir string) bool {
	config, err := os.Stat(configDir)
	if err != nil {
		return false
	}
	own, err := os.Stat(home.Dir())
	return err == nil && os.SameFile(config, own)
}

// hasPlaceholderSource reports whether the repo's data sources are still what
// init wrote for the user to replace, whose type says nothing about the repo.
// The comments aren't compared: they differ between versions of anfra.
func hasPlaceholderSource(r repo.Local) bool {
	b, err := os.ReadFile(filepath.Join(r.ConfigDir, datasource.FileName))
	if err != nil {
		return false
	}
	var got, placeholder any
	if yaml.Unmarshal(b, &got) != nil || yaml.Unmarshal([]byte(dataSourcesHeader+warehouseSource), &placeholder) != nil {
		return false
	}
	return reflect.DeepEqual(got, placeholder)
}

// startUsageSender sends the events that are ready, if any, from a process of
// its own. A variable, for tests.
var startUsageSender = func() {
	if usageStats().ReadyToSend() {
		spawnReaped("__usage-send")
	}
}

// spawnReaped is spawnDetached, waiting for the child in the background: it
// outlives this process, and when it doesn't, it leaves no zombie.
func spawnReaped(args ...string) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe, args...) //nolint:gosec // fixed args, our own binary
	proc.Detach(cmd)
	if cmd.Start() == nil {
		go func() { _ = cmd.Wait() }()
	}
}

// newUsageSendCmd is a hidden command run detached in the background to send
// the recorded events.
func newUsageSendCmd() *cobra.Command {
	return &cobra.Command{
		Use:    "__usage-send",
		Hidden: true,
		Args:   cobra.NoArgs,
		Run:    func(cmd *cobra.Command, _ []string) { usageStats().Send(cmd.Context()) },
	}
}

// markUsageStatsHintSeen has `anfra version` give its usage stats hint once: a
// run of it that printed the hint counts. A hook's counts only if the hook says
// it passes the hints on to the agent, since most of what hooks run is discarded.
func markUsageStatsHintSeen(name string) {
	if name != "version" || usagestats.FromHook() && !envflag.On(envflag.HintsPassedOn) {
		return
	}
	if s := usageStats(); s.NoticeDue() {
		s.MarkNoticeShown()
	}
}

// usageStatsInfo is what `anfra version` says of usage stats; nil when this
// anfra has nowhere to send them, and so records none.
func usageStatsInfo() *command.UsageStatsInfo {
	s := usageStats()
	if !s.Available() {
		return nil
	}
	mode, _ := s.Mode()
	return &command.UsageStatsInfo{Mode: string(mode), NoticeDue: s.NoticeDue()}
}
