package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/holistics/anfra/shared/jsonkit"
)

// tools are the Claude Code tools the agent may use: the shell, the files,
// the skills, and subagents, such as the plugin's aql-writer and Claude
// Code's web-fetch. An agent reads the web with curl or with web-fetch.
var tools = []string{"Bash", "Read", "Edit", "Write", "Glob", "Grep", "Skill", "Task"}

// runConfig is how a run runs its trials.
type runConfig struct {
	fixture   string
	model     string
	effort    string
	maxTurns  int
	maxBudget float64
	timeout   time.Duration
}

// trialResult is one trial: what the agent spent, and how its work scored.
type trialResult struct {
	Task   string        `json:"task"`
	Arm    string        `json:"arm"`
	Trial  int           `json:"trial"`
	Pass   bool          `json:"pass"`
	Checks []checkResult `json:"checks"`
	Agent  agentRun      `json:"agent"`
	Dir    string        `json:"dir"`
}

func runCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	var arms []string
	fs.Func("arm", "an arm, as name=ref: anfra, its skills and its AGENTS.md block, from the commit that ref names. Give two or more", func(s string) error {
		arms = append(arms, s)
		return nil
	})
	var cfg runConfig
	fs.StringVar(&cfg.fixture, "fixture", "../anfra-sample-ecommerce", "the repo each trial starts from, a checkout of holistics/anfra-sample-ecommerce")
	fs.StringVar(&cfg.model, "model", "", "the Claude model the agent runs, such as claude-opus-5-5")
	fs.StringVar(&cfg.effort, "effort", "", "the agent's effort: low, medium, high, xhigh or max. Claude Code's default if empty")
	fs.IntVar(&cfg.maxTurns, "max-turns", 80, "the most turns a trial may take")
	fs.Float64Var(&cfg.maxBudget, "max-budget", 5, "the most a trial may spend, in US dollars")
	fs.DurationVar(&cfg.timeout, "timeout", 25*time.Minute, "the longest a trial may run")
	taskList := fs.String("tasks", "", "the tasks to run, comma-separated. Every task in evals/tasks if empty")
	trials := fs.Int("trials", 3, "the trials of each task in each arm")
	parallel := fs.Int("parallel", 2, "how many trials run at once")
	out := fs.String("out", "", "the folder to write the run into, outside any repo. anfra-evals/<time> in the temporary folder if empty")
	docsAsset := fs.String("docs", ".docs/docs.gob.gz", "the docs an arm's anfra serves, which scripts/docs-corpus wrote")
	sidecars := fs.String("sidecars", ".sidecars", "the folder holding anfra-node and anfra-canal, which make sidecars downloads")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if cfg.model == "" {
		return errors.New("name the agent's model with -model, such as -model claude-opus-5-5")
	}
	if len(arms) == 0 {
		return errors.New("give the arms to compare with -arm, such as -arm with=agent-docs/mvp -arm without=main")
	}
	tasks, err := loadTasks(splitList(*taskList))
	if err != nil {
		return err
	}
	if *out == "" {
		*out = filepath.Join(os.TempDir(), "anfra-evals", time.Now().Format("2006-01-02T150405"))
	}
	runDir, err := filepath.Abs(*out)
	if err != nil {
		return err
	}
	if err := checkNoGuidance(runDir); err != nil {
		return err
	}
	if cfg.fixture, err = filepath.Abs(cfg.fixture); err != nil {
		return err
	}
	env, err := newArmEnv(*sidecars, *docsAsset, runDir)
	if err != nil {
		return err
	}

	var prepared []arm
	for _, spec := range arms {
		name, ref, ok := strings.Cut(spec, "=")
		if !ok || name == "" || ref == "" {
			return fmt.Errorf("-arm %q: write it as name=ref, such as with=agent-docs/mvp", spec)
		}
		fmt.Fprintf(os.Stderr, "building arm %s from %s\n", name, ref)
		a, err := prepareArm(ctx, filepath.Join(runDir, "arms", name), name, ref, env)
		if err != nil {
			return err
		}
		prepared = append(prepared, a)
	}
	// Every trial is scored with the first arm's anfra, so that the arms
	// differ only in what the agent did.
	scorer := filepath.Join(prepared[0].Bin, "anfra")
	if err := writeJSON(filepath.Join(runDir, "run.json"), map[string]any{
		"arms": prepared, "model": cfg.model, "effort": cfg.effort, "trials": *trials,
		"max_turns": cfg.maxTurns, "max_budget": cfg.maxBudget, "timeout": cfg.timeout.String(),
		"fixture": cfg.fixture, "tools": tools, "scored_with": prepared[0].Name,
	}); err != nil {
		return err
	}

	var jobs []trial
	for n := 1; n <= *trials; n++ {
		for _, t := range tasks {
			for _, a := range prepared {
				dir := filepath.Join(runDir, "trials", t.Name, a.Name+"-"+strconv.Itoa(n))
				jobs = append(jobs, trial{task: t, arm: a, n: n, dir: dir})
			}
		}
	}
	results := filepath.Join(runDir, "results.jsonl")
	var mu sync.Mutex
	sem := make(chan struct{}, max(1, *parallel))
	var wg sync.WaitGroup
	done := 0
	for _, j := range jobs {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			res := runTrial(ctx, cfg, j, scorer)
			mu.Lock()
			defer mu.Unlock()
			done++
			if err := appendJSONL(results, res); err != nil {
				fmt.Fprintln(os.Stderr, "evals:", err)
			}
			verdict := "pass"
			if !res.Pass {
				verdict = "FAIL"
			}
			fmt.Fprintf(os.Stderr, "[%d/%d] %s %s #%d: %s, %d turns, $%.2f, %s\n", done, len(jobs), j.task.Name, j.arm.Name, j.n,
				verdict, res.Agent.Turns, res.Agent.CostUSD, res.Agent.Outcome)
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	return reportCommand([]string{runDir})
}

func newArmEnv(sidecars, docsAsset, runDir string) (armEnv, error) {
	var env armEnv
	var err error
	if env.node, err = filepath.Abs(filepath.Join(sidecars, "anfra-node")); err != nil {
		return env, err
	}
	if env.canal, err = filepath.Abs(filepath.Join(sidecars, "anfra-canal")); err != nil {
		return env, err
	}
	for _, f := range []string{env.node, env.canal} {
		if _, err := os.Stat(f); err != nil {
			return env, fmt.Errorf("%w. Download the sidecars with `make sidecars`", err)
		}
	}
	// A copy, so that rebuilding the docs during a run changes nothing.
	data, err := os.ReadFile(docsAsset)
	if err != nil {
		return env, fmt.Errorf("%w. Build the docs with scripts/docs-corpus", err)
	}
	env.docsAsset = filepath.Join(runDir, "docs.gob.gz")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return env, err
	}
	return env, os.WriteFile(env.docsAsset, data, 0o600) //nolint:gosec // G703: the developer names the run folder
}

// trial is one run of the agent on a task, in an arm, in its own folder.
type trial struct {
	task task
	arm  arm
	n    int
	dir  string
}

// checkNoGuidance refuses a run folder under a folder with an AGENTS.md or
// a CLAUDE.md, such as the anfra checkout, because Claude Code reads those
// of every folder above the one it runs in.
func checkNoGuidance(runDir string) error {
	for dir := filepath.Dir(runDir); ; dir = filepath.Dir(dir) {
		for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return fmt.Errorf("the run folder %s is under %s, whose %s every trial's agent would read. Pick a folder outside any repo with -out", runDir, dir, name)
			}
		}
		if dir == filepath.Dir(dir) {
			return nil
		}
	}
}

// runTrial copies the fixture, runs the agent on the task in it, and scores
// what it left, with the anfra scorer names.
func runTrial(ctx context.Context, cfg runConfig, j trial, scorer string) trialResult {
	res := trialResult{Task: j.task.Name, Arm: j.arm.Name, Trial: j.n, Dir: j.dir}
	repo := filepath.Join(j.dir, "repo")
	if err := setUpRepo(ctx, cfg.fixture, j.task, j.arm, repo); err != nil {
		res.Checks = []checkResult{{Name: "setup", Detail: err.Error()}}
		return res
	}
	res.Agent = runAgent(ctx, cfg, j.task, j.arm, j.dir, repo)
	res.Checks = score(ctx, anfraCLI{bin: scorer, repo: repo}, j.task)
	res.Pass = passed(res.Checks)
	if err := writeJSON(filepath.Join(j.dir, "result.json"), res); err != nil {
		fmt.Fprintln(os.Stderr, "evals:", err)
	}
	return res
}

// setUpRepo makes repo a git repo of the fixture, with the task's setup and
// the arm's AGENTS.md committed, so that `git diff` shows what the agent did.
func setUpRepo(ctx context.Context, fixture string, t task, a arm, repo string) error {
	if err := copyTree(fixture, repo); err != nil {
		return fmt.Errorf("copy the fixture: %w", err)
	}
	setup := filepath.Join(t.Dir, "setup")
	if _, err := os.Stat(setup); err == nil {
		if err := copyTree(setup, repo); err != nil {
			return fmt.Errorf("copy the task's setup: %w", err)
		}
	}
	agentsMD := filepath.Join(repo, "AGENTS.md")
	if _, err := os.Stat(agentsMD); err == nil {
		return errors.New("the fixture has an AGENTS.md, which the arm's block would have to merge into")
	}
	if err := os.WriteFile(agentsMD, a.AgentsMD, 0o600); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"add", "-A"},
		{"-c", "user.name=evals", "-c", "user.email=evals@localhost", "commit", "-q", "-m", "fixture"},
	} {
		if _, err := output(ctx, repo, "git", args...); err != nil {
			return err
		}
	}
	return nil
}

// runAgent runs Claude Code headless in the repo, and reads what it did from
// its transcript. Only the arm's plugin, and no setting or MCP server of the
// user's, reach it.
func runAgent(ctx context.Context, cfg runConfig, t task, a arm, dir, repo string) agentRun {
	args := []string{
		"-p", t.prompt(),
		"--model", cfg.model,
		"--output-format", "stream-json", "--verbose",
		"--max-turns", strconv.Itoa(cfg.maxTurns),
		"--max-budget-usd", strconv.FormatFloat(cfg.maxBudget, 'f', -1, 64),
		"--setting-sources", "project",
		"--strict-mcp-config",
		"--permission-mode", "bypassPermissions",
		"--tools", strings.Join(tools, " "),
		"--no-session-persistence",
		"--plugin-dir", a.Plugin,
	}
	if cfg.effort != "" {
		args = append(args, "--effort", cfg.effort)
	}
	transcript := filepath.Join(dir, "transcript.jsonl")
	run := agentRun{}
	stdout, err := os.Create(transcript)
	if err != nil {
		run.Outcome = "error: " + err.Error()
		return run
	}
	defer stdout.Close()
	stderr, err := os.Create(filepath.Join(dir, "claude.stderr"))
	if err != nil {
		run.Outcome = "error: " + err.Error()
		return run
	}
	defer stderr.Close()

	runCtx, cancel := context.WithTimeout(ctx, cfg.timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "claude", args...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "PATH="+a.Bin+string(os.PathListSeparator)+os.Getenv("PATH"), "ANFRA_NO_UPDATE_NOTIFIER=1")
	cmd.Stdout, cmd.Stderr = stdout, stderr
	// Its own process group, so that what the agent left running, such as
	// anfra serve, stops with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	start := time.Now()
	runErr := cmd.Run()
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	stopLeftovers(repo)
	run = readTranscript(transcript)
	run.WallSeconds = time.Since(start).Seconds()
	switch {
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		run.Outcome = "timeout"
	case run.Outcome == "" && runErr != nil:
		run.Outcome = "error: " + runErr.Error()
	case run.Outcome == "":
		run.Outcome = "no result"
	}
	return run
}

// stopLeftovers stops what the agent left running in the repo, such as
// anfra serve and its sidecars. Claude Code runs each shell command in a
// process group of its own, so stopping the agent's group misses them. It
// reads each process's working folder from /proc, so it works on Linux only.
func stopLeftovers(repo string) {
	procs, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	for _, p := range procs {
		pid, err := strconv.Atoi(p.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		cwd, err := os.Readlink(filepath.Join("/proc", p.Name(), "cwd"))
		if err == nil && (cwd == repo || strings.HasPrefix(cwd, repo+string(filepath.Separator))) {
			_ = syscall.Kill(pid, syscall.SIGTERM)
		}
	}
}

// copyTree copies the files under src into dst, over any already there,
// leaving out .git.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // G122: the fixture and the tasks are ours
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm()) //nolint:gosec // G703: under the trial's folder
	})
}

func writeJSON(path string, v any) error {
	b, err := jsonkit.MarshalIndent(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

func appendJSONL(path string, v any) error {
	b, err := jsonkit.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
