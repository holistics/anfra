package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/cliui"
	"github.com/holistics/anfra/internal/experimental/observability"
	"github.com/holistics/anfra/internal/experimental/observability/stack"
	"github.com/holistics/anfra/internal/home"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/internal/publish"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/telemetry"
	sharedrepoconfig "github.com/holistics/anfra/shared/repoconfig"
	sharedtelemetry "github.com/holistics/anfra/shared/telemetry"
)

// newExperimentalCmd groups the commands that may change, or go, in a minor
// release, and that a release's changelog notes when they do. Leaving the group
// is a rename: the old name then stays, hidden, for a release.
func newExperimentalCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "experimental",
		Short: "Commands that may change, or go, in a minor release",
		Long: "Commands that may change, or go, in a minor release, with their settings (ANFRA_EXPERIMENTAL_*).\n" +
			"The changelog says when one does.",
	}
	cmd.AddCommand(newObservabilityCmd())
	return cmd
}

// newObservabilityCmd groups the commands for recording what anfra does in the
// user's own endpoint (docs/designs/observability.md). Its own commands are
// CLI-only. The task ops (internal/command/task) join them, under task
// (appCommands).
func newObservabilityCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "observability",
		Short: "Record what each anfra command does, to your own OpenTelemetry endpoint",
		Long: "Record what each anfra command does, to your own OpenTelemetry endpoint, so you or your agent can look back at it:\n" +
			"each command's steps, how long each took, and each query's row count.\n\n" +
			"The record is yours, not usage tracking by the developers of anfra or Holistics. Nothing is sent to the internet\n" +
			"unless you set an endpoint there.\n\n" +
			"To turn it on, in the repo's folder:\n" +
			"  1. anfra experimental observability init  writes the repo's local observability stack's compose file\n" +
			"  2. docker compose -f <file> up -d         starts the stack: the file init's hint names\n" +
			"  3. " + sharedtelemetry.EnabledVar + "=1 and OTEL_EXPORTER_OTLP_ENDPOINT=<url>, in the environment of whatever\n" +
			"     runs anfra: the URL init's hint gives\n" +
			"An endpoint alone turns nothing on.\n" +
			"To reach every command in the repo, whatever starts it, set experimental: {observability: {enabled: true, endpoint: <url>}}\n" +
			"in " + observability.File + " instead, or in " + sharedrepoconfig.FilePath + " for the whole team.\n" +
			"To record to a collector you already run, skip 1 and 2, and give its endpoint.\n\n" +
			"A trace holds your data: what a command asked for, the SQL it ran, what came back (never a query's rows),\n" +
			"and an error's message and stack. " + sharedtelemetry.DataVar + "=0 in the environment leaves it out, and so\n" +
			"does data: false beside endpoint in a settings file, which the environment wins over. anfra warns when it is\n" +
			"on by default and the endpoint is on another machine.\n\n" +
			"When a settings file sets an endpoint on another machine, nothing goes there until you allow it, with\n" +
			"`" + observability.AllowCommand + " <addr>`.\n\n" +
			"To also label each command with the coding agent's session and task it ran for, so an agent's work can be\n" +
			"read together, set " + sharedtelemetry.AgentTracingVar + "=1, or agent_tracing: true beside endpoint. It is off by default.\n\n" +
			"`anfra status` shows where anfra records, whether the endpoint answers, and each setting with what set it.",
	}
	cmd.AddCommand(newObservabilityInitCmd(), newObservabilityAllowCmd())
	return cmd
}

// observabilityAllowResult is what the user decided, and what is left to do.
type observabilityAllowResult struct {
	Message  string   `json:"message" doc:"the outcome, in a sentence"`
	Endpoint string   `json:"endpoint" doc:"the endpoint the settings file sets"`
	Allowed  bool     `json:"allowed" doc:"whether the user allowed it"`
	Data     bool     `json:"data" doc:"whether the traces hold the user's data"`
	Hints    []string `json:"hints,omitempty" doc:"what to do next, if any"`
}

func newObservabilityAllowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "allow <addr>",
		Short: "Allow or refuse sending this repo's traces to the endpoint its settings files set on another machine",
		Long: "Allow or refuse sending this repo's traces to the endpoint its settings files set on another machine.\n\n" +
			"Others can write " + sharedrepoconfig.FilePath + ", and an agent can write it or " + observability.File + ",\n" +
			"so the endpoint may not be one you chose. anfra sends nothing there until you allow it. It asks again\n" +
			"if the endpoint changes, or if the traces would start to hold your data. Run it again to change your answer.\n\n" +
			"<addr> is the endpoint's host, with its port if it has one, such as traces.example.com:4318, or its whole URL.\n" +
			"It must be the endpoint the settings files set, so you allow the one you named.\n\n" +
			"It asks in a terminal, and has no flag to answer with, since the answer is yours, not an agent's. An endpoint in\n" +
			"the environment needs no approval, nor does one on this machine.\n\n" +
			"Agents: ask the user to run it.",
		Args: cobra.MaximumNArgs(1), // none is refused below, naming the endpoint
		RunE: func(cmd *cobra.Command, args []string) error {
			cwd, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("resolve repo dir: %w", err)
			}
			req, asks, err := observability.Requested(cwd)
			if err != nil {
				return clierr.Precondition("The observability settings are wrong: %v", err)
			}
			if !asks {
				return clierr.Precondition("There is nothing to allow: no settings file of this repo sets an endpoint on another machine. `anfra status` shows where they go.")
			}
			if len(args) == 0 || !req.Names(args[0]) {
				return clierr.Precondition("Name the endpoint to allow. %s line %d sets this repo's traces to go to %s. "+
					"If the user wants that, they can run `%s` in a terminal.", req.Source.File, req.Source.Line, req.Host(), req.AllowCommand())
			}
			if output.nonInteractive || !cliui.CanInteract(cmd.InOrStdin(), cmd.ErrOrStderr()) {
				return clierr.Precondition("Only the user can allow sending this repo's traces to %s, so anfra asks in a terminal. "+
					"Ask them to run `%s` there. In a container or CI, set OTEL_EXPORTER_OTLP_ENDPOINT in the environment instead.", req.Host(), req.AllowCommand())
			}
			ask, _ := stdinQuestions(cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr())
			res, err := decideRequest(cmd.Context(), cwd, req, ask)
			if err != nil {
				return err
			}
			if res.Allowed && !observabilitySettings.Enabled() {
				res.Hints = append(res.Hints, fmt.Sprintf("Observability is off, so nothing is sent yet. To turn it on, set %s=1 in the environment, or %s.enabled to true in %s.",
					sharedtelemetry.EnabledVar, sharedrepoconfig.ObservabilityKey, observability.File))
			}
			if _, ok := findServer(cmd.Context(), repo.Resolve(cwd)); ok {
				res.Hints = append(res.Hints, "`anfra serve` is running for this repo, and keeps the answer from when it started. Restart it to apply this one.")
			}
			return writeResult(cmd, res)
		},
	}
	markPrettyOutput(cmd)
	markInteractable(cmd)
	resultIs[observabilityAllowResult](cmd)
	return cmd
}

// decideRequest asks the user about req, the request of the repo at dir, and
// records the answer. An interrupted question records none.
func decideRequest(ctx context.Context, dir string, req observability.Request, ask publish.Prompt) (observabilityAllowResult, error) {
	yes, ok := publish.Confirm(ask, allowQuestion(req))
	if err := ctx.Err(); err != nil {
		return observabilityAllowResult{}, err
	}
	if !ok {
		return observabilityAllowResult{}, clierr.Precondition("Nobody answered, so nothing changed. Run `%s` in a terminal.", req.AllowCommand())
	}
	if err := observability.Decide(dir, req, yes); err != nil {
		return observabilityAllowResult{}, commandFailedWith(fmt.Sprintf("Can't save your answer: %v.", err), nil)
	}
	res := observabilityAllowResult{Endpoint: telemetry.Destination{URL: req.Endpoint}.Redacted(), Allowed: yes, Data: req.Data}
	if yes {
		res.Message = "Allowed. This repo's traces can go to " + req.Host() + " from the next command."
	} else {
		res.Message = "Refused. This repo's traces don't go to " + req.Host() + ", and anfra won't ask again unless the endpoint changes."
	}
	return res, nil
}

func allowQuestion(req observability.Request) string {
	holds := "They leave your data out, but name each command, this computer and your system user."
	if req.Data {
		holds = "They hold your data, such as filter values and SQL, and name this computer and your system user."
	}
	return fmt.Sprintf("Send this repo's traces to %s? It is not on this machine, and %s sets it on line %d. %s",
		req.Host(), req.Source.File, req.Source.Line, holds)
}

// observabilityInitResult is what init wrote, and what is left to do.
type observabilityInitResult struct {
	Message string              `json:"message" doc:"the outcome, in a sentence"`
	Files   []observabilityFile `json:"files" doc:"the files init writes"`
	Hints   []string            `json:"hints,omitempty" doc:"what to do next: start the local observability stack, point anfra at it, check it"`
}

// observabilityFile is a file init writes, and what it did to it.
type observabilityFile struct {
	Path   string `json:"path" doc:"the file, absolute"`
	Change string `json:"change" doc:"what init did to it" enum:"created,updated,unchanged"`
}

func newObservabilityInitCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Write this repo's local observability stack's compose file, for Docker to run",
		Long: "Write the compose file of this repo's local observability stack to " + home.Shown(filepath.Join(home.Dir(), "repos", "<repo id>", "observability", stack.FileName)) + ".\n" +
			"The stack is an OpenTelemetry collector that receives anfra's traces, and ClickHouse, which keeps them for three\n" +
			"days. Each repo has its own, on ports of its own, so stacks of several repos run side by side. init starts\n" +
			"nothing, and changes no setting. Its hints say how to start the stack with Docker, and how to point\n" +
			"the repo's commands at it.\n\n" +
			"Run it again after upgrading anfra: it rewrites the compose file it wrote, for the new version, keeping its\n" +
			"ports. If a compose.yaml that anfra didn't write is there, init leaves it alone and fails.\n\n" +
			"Its result opens with message, the outcome; then files, each with whether init created, updated or\n" +
			"left it; and hints, last, what to do next.\n\n" +
			"`anfra experimental observability --help` says what a trace holds of your data, and how to set it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cwd, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("resolve repo dir: %w", err)
			}
			if info, err := os.Stat(filepath.Join(cwd, repo.ConfigDirName)); err != nil || !info.IsDir() {
				return clierr.Precondition("This folder isn't an anfra repo, and each repo has its own observability stack. " +
					"Run `anfra experimental observability init` in the repo's folder, or `anfra init` first.")
			}
			r := repo.Resolve(cwd)
			dir := filepath.Join(r.DataDir, "observability")
			w, err := stack.Write(dir, stack.Spec{Version: meta.Version, Name: stack.Name(r.ID), Taken: otherStacksPorts(dir)})
			if errors.Is(err, stack.ErrNotOurs) {
				return clierr.Precondition("%s is a compose file that anfra didn't write, so init leaves it alone. "+
					"Move it elsewhere, then run `anfra experimental observability init` again.", home.Shown(w.Path))
			}
			if err != nil {
				return commandFailedWith(fmt.Sprintf("Can't write the compose file in %s: %v.", home.Shown(dir), err), nil)
			}
			return writeResult(cmd, observabilityInitResult{
				Message: initMessage(w.Change),
				Files:   []observabilityFile{{Path: w.Path, Change: string(w.Change)}},
				Hints:   initHints(cmd, r, w),
			})
		},
	}
	markPrettyOutput(cmd)
	resultIs[observabilityInitResult](cmd)
	return cmd
}

// otherStacksPorts are the ports of the other repos' stacks on this machine,
// which a new stack avoids even while they are stopped.
func otherStacksPorts(own string) []int {
	files, _ := filepath.Glob(filepath.Join(home.Dir(), "repos", "*", "observability", stack.FileName))
	var taken []int
	for _, f := range files {
		if filepath.Dir(f) == own {
			continue
		}
		if p, ok := stack.PortsIn(f); ok {
			taken = append(taken, p.List()...)
		}
	}
	return taken
}

func initMessage(c stack.Change) string {
	switch c {
	case stack.Updated:
		return "Updated this repo's local observability stack's compose file for this anfra version. Run `docker compose up -d` with it to upgrade the stack."
	case stack.Unchanged:
		return "This repo's local observability stack's compose file is already this anfra version's."
	default:
		return "Wrote this repo's local observability stack's compose file. Start the stack with Docker, then point the repo's commands at it."
	}
}

// initHints are the steps init leaves to the user: start the stack, point the
// repo at it unless something else already does, restart its server, check.
func initHints(cmd *cobra.Command, r repo.Local, w stack.Written) []string {
	shown := home.Shown(w.Path)
	endpoint := w.Ports.Endpoint()
	variables := "`" + sharedtelemetry.EnabledVar + "=1` and `OTEL_EXPORTER_OTLP_ENDPOINT=" + endpoint + "`"
	inFile := fmt.Sprintf("To reach every command in the repo, whatever starts it, such as an agent in an IDE, add `experimental: {observability: {enabled: true, endpoint: %s}}` to %s instead, creating the file if it isn't there.",
		endpoint, observability.File)
	hints := []string{"Start the local observability stack: `docker compose -f " + shown + " up -d`. It needs Docker, and downloads its images the first time."}
	switch dest := telemetry.Current(observabilitySettings); {
	case dest.Disabled():
		hints = append(hints, fmt.Sprintf("Then unset %s, which turns observability off whatever else is set, and point the repo's commands at the stack: "+
			"set %s in the environment of whatever runs anfra, such as your shell. %s", dest.From, variables, inFile))
	case dest.URL == "":
		hints = append(hints, fmt.Sprintf("Then point the repo's commands at it: set %s in the environment of whatever runs anfra, such as your shell. %s", variables, inFile))
	case dest.URL != endpoint:
		hints = append(hints, fmt.Sprintf("Traces go to %s now, set by %s. To record to this repo's stack instead, set it to %s.", dest.Redacted(), dest.From, endpoint))
	}
	if _, ok := findServer(cmd.Context(), r); ok {
		hints = append(hints, "`anfra serve` is running for this repo, so restart it once the endpoint is set, to record its commands.")
	}
	hints = append(hints, "To check it, run `anfra status`, which says where traces go, and whether observability is on or failing.")
	return hints
}
