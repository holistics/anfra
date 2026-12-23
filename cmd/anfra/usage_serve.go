package main

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/holistics/anfra/internal/app"
	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/usagestats"
	"github.com/holistics/anfra/shared/apikit"
	catalog "github.com/holistics/anfra/shared/usagestats"
)

// noUsageStatsHeader marks a call the server doesn't record: one the CLI forwards,
// which it records itself unless it's opted out, or one the Data Apps' page makes
// for itself (web/appserve/src/lib/server.ts), which no one chose to run.
const noUsageStatsHeader = "X-Anfra-No-Usage-Stats"

type noUsageStatsKey struct{}

// passNoUsageStats passes noUsageStatsHeader down to the ops, which see no request.
func passNoUsageStats(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(noUsageStatsHeader) != "" {
			r = r.WithContext(context.WithValue(r.Context(), noUsageStatsKey{}, true))
		}
		next.ServeHTTP(w, r)
	})
}

// recordedOps are a server's ops, each call to one recorded as coming through
// door: "http" or "mcp".
type recordedOps struct {
	apikit.OpSet[command.CommandContext]
	door string
}

func (s recordedOps) Ops() []apikit.Op[command.CommandContext] {
	ops := s.OpSet.Ops()
	recorded := make([]apikit.Op[command.CommandContext], len(ops))
	for i, o := range ops {
		recorded[i] = recordedOp{o, s.door}
	}
	return recorded
}

func (s recordedOps) Lookup(name string) (apikit.Op[command.CommandContext], bool) {
	o, ok := s.OpSet.Lookup(name)
	if !ok {
		return nil, false
	}
	return recordedOp{o, s.door}, true
}

type recordedOp struct {
	apikit.Op[command.CommandContext]
	door string
}

func (o recordedOp) Invoke(ctx context.Context, rt *apikit.Runtime, cc command.CommandContext, raw []byte) (any, error) {
	start := time.Now()
	out, err := o.Op.Invoke(ctx, rt, cc, raw)
	o.record(ctx, out, err, time.Since(start))
	return out, err
}

func (o recordedOp) InvokeStream(ctx context.Context, rt *apikit.Runtime, cc command.CommandContext, raw []byte, emit func(any) error) error {
	start := time.Now()
	err := o.Op.InvokeStream(ctx, rt, cc, raw, emit)
	o.record(ctx, nil, err, time.Since(start))
	return err
}

func (o recordedOp) record(ctx context.Context, out any, err error, took time.Duration) {
	name := strings.TrimPrefix(o.Meta().Name, command.OpName(""))
	if ctx.Value(noUsageStatsKey{}) != nil {
		return
	}
	switch {
	case err != nil && ctx.Err() != nil:
		err = clierr.Interrupted // the caller went away
	case err == nil && out != nil:
		if c, ok := app.Find(name); ok {
			if valid, verr := c.Valid(out); verr == nil && !valid {
				err = &exitCodeError{code: 1} // as the CLI has it
			}
		}
	}
	env := usagestats.ServerEnvironment()
	env.Agent = usagestats.AgentNamed(apikit.MCPClientName(ctx))
	recordUsage(os.Stderr, catalog.CommandRan, env, commandRan(name, o.door, err, took))
}

// recordAppOpened records that someone opened a Data App.
func recordAppOpened() {
	recordUsage(os.Stderr, catalog.AppOpened, usagestats.ServerEnvironment(), catalog.AppOpenedFields{})
}

// usageStatsEvery is how often anfra serve describes its repo, at most once a
// day, and sends what's ready: no command may run for days beside it.
const usageStatsEvery = time.Hour

func serveUsageStats(r repo.Local) func(context.Context) error {
	return func(context.Context) error {
		describeRepo(os.Stderr, r, usagestats.ServerEnvironment())
		startUsageSender()
		return nil
	}
}

// serveStoppedError is a server that failed after it had started listening.
type serveStoppedError struct{ err error }

func (e *serveStoppedError) Error() string { return e.err.Error() }
func (e *serveStoppedError) Unwrap() error { return e.err }
