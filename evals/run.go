package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/holistics/anfra/shared/jsonkit"
)

// builtinTools are pi's built-in tools the agent may use: the shell and the
// files. It loads a skill by reading its SKILL.md, and reads the web with
// curl. pi has no subagents, so the plugin's aql-writer isn't available.
var builtinTools = []string{"read", "bash", "edit", "write", "grep", "find", "ls"}

// runConfig is how a run runs its trials.
type runConfig struct {
	fixture   string
	maxTurns  int
	maxBudget float64
	timeout   time.Duration
	pi        piEnv
	// runDir is the run's folder, and checkout the anfra checkout the run
	// builds from, which the agent mustn't read.
	runDir, checkout string
	// agentEnv is what each trial's anfra runs with: copies of the
	// sidecars and the docs in a folder whose path names neither the run
	// nor the checkout.
	agentEnv armEnv
}

// piEnv is the pi that every trial runs: its version, and the agent folder
// it runs with instead of the user's. That folder holds only the user's
// sign-ins and custom models, so none of the user's settings, extensions,
// skills, prompts, MCP servers or AGENTS.md reach the agent.
type piEnv struct {
	version  string
	agentDir string
	// extensions are the only extensions pi loads, such as one that adds a
	// model's provider, and tools the tools the agent may use: pi's
	// built-in ones and those that -tool adds from the extensions.
	extensions, tools []string
}

// trialResult is one trial: what the agent spent, and how its work scored.
type trialResult struct {
	Task   string        `json:"task"`
	Model  string        `json:"model"`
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
	var models []string
	fs.Func("model", "a model the agent runs, as pi names it: provider/id, then :thinking for its thinking level, such as deepseek/deepseek-flash:max. Give one or more", func(s string) error {
		models = append(models, s)
		return nil
	})
	var cfg runConfig
	fs.StringVar(&cfg.fixture, "fixture", "../anfra-sample-ecommerce", "the repo each trial starts from, a checkout of holistics/anfra-sample-ecommerce")
	piUserDir := fs.String("pi-agent-dir", defaultPiAgentDir(), "your pi agent folder, whose auth.json and models.json the agent signs in with. Nothing else in it reaches the agent")
	var extensions []string
	fs.Func("extension", "an extension that pi loads, a file or a package's folder, such as one that adds a model's provider (~/.pi/agent/git/github.com/dmmulroy/pi-claude-cli). Give one only for a provider, because an extension can change the agent's tools and prompt", func(s string) error {
		abs, err := filepath.Abs(s)
		if err != nil {
			return err
		}
		if _, err := os.Stat(abs); err != nil {
			return err
		}
		extensions = append(extensions, abs)
		return nil
	})
	agentTools := slices.Clone(builtinTools)
	fs.Func("tool", "a tool that an -extension adds, which the agent may use besides pi's built-in tools, such as web_search. Give it once for each tool", func(s string) error {
		agentTools = append(agentTools, s)
		return nil
	})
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
	if len(models) == 0 {
		return errors.New("name the agent's models with -model, such as -model deepseek/deepseek-flash:max")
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
	cfg.runDir = runDir
	if cfg.checkout, err = os.Getwd(); err != nil {
		return err
	}
	if cfg.agentEnv, err = newAgentEnv(ctx, env); err != nil {
		return err
	}
	defer os.RemoveAll(cfg.agentEnv.dir)
	if cfg.pi, err = newPiEnv(ctx, *piUserDir, filepath.Join(runDir, "pi")); err != nil {
		return err
	}
	cfg.pi.extensions, cfg.pi.tools = extensions, agentTools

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
		"arms": prepared, "models": models, "pi": cfg.pi.version, "extensions": extensions, "trials": *trials,
		"max_turns": cfg.maxTurns, "max_budget": cfg.maxBudget, "timeout": cfg.timeout.String(),
		"fixture": cfg.fixture, "tools": agentTools, "scored_with": prepared[0].Name,
	}); err != nil {
		return err
	}

	var jobs []trial
	for n := 1; n <= *trials; n++ {
		for _, t := range tasks {
			for _, m := range models {
				for _, a := range prepared {
					dir := filepath.Join(runDir, "trials", t.Name, modelDir.Replace(m), a.Name+"-"+strconv.Itoa(n))
					jobs = append(jobs, trial{task: t, model: m, arm: a, n: n, dir: dir})
				}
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
			fmt.Fprintf(os.Stderr, "[%d/%d] %s %s %s #%d: %s, %d turns, $%.2f, %s\n", done, len(jobs), j.task.Name, j.model, j.arm.Name, j.n,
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

// newAgentEnv copies the sidecars and the docs into a folder of the
// temporary folder, for the trials' anfra. The arms' own anfra, which
// scores the trials, names the sidecars in the checkout, so an agent that
// read its anfra's script would find the checkout, with anfra's source and
// the skills' whole reference. The copy is made once per run, and removed
// when the run ends.
func newAgentEnv(ctx context.Context, env armEnv) (armEnv, error) {
	dir, err := os.MkdirTemp("", "anfra-tools-")
	if err != nil {
		return armEnv{}, err
	}
	agent := armEnv{
		dir:       dir,
		node:      filepath.Join(dir, "anfra-node"),
		canal:     filepath.Join(dir, "anfra-canal"),
		docsAsset: filepath.Join(dir, "docs.gob.gz"),
	}
	for src, dst := range map[string]string{env.node: agent.node, env.canal: agent.canal, env.docsAsset: agent.docsAsset} {
		if err := linkOrCopy(ctx, src, dst); err != nil {
			os.RemoveAll(dir)
			return armEnv{}, err
		}
	}
	return agent, nil
}

// linkOrCopy makes dst the same file as src: a hard link, or a copy when
// they're on different file systems.
func linkOrCopy(ctx context.Context, src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	_, err := output(ctx, "", "cp", "--preserve=mode", src, dst)
	return err
}

// trial is one run of the agent on a task, with a model, in an arm, in its
// own folder.
type trial struct {
	task  task
	model string
	arm   arm
	n     int
	dir   string
}

// modelDir makes a model's name, such as deepseek/deepseek-flash:max, a
// folder's name.
var modelDir = strings.NewReplacer("/", "_", ":", "_")

// defaultPiAgentDir is the user's pi agent folder, as pi finds it.
func defaultPiAgentDir() string {
	if dir := os.Getenv("PI_CODING_AGENT_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".pi", "agent")
}

// piFiles are the files of the user's pi agent folder that the agent's
// gets: the sign-ins, and custom providers and models.
var piFiles = []string{"auth.json", "models.json"}

// newPiEnv makes the agent folder that every trial's pi runs with, in dir.
// It links the user's piFiles into it, so that no secret is copied into
// the run folder.
func newPiEnv(ctx context.Context, userDir, dir string) (piEnv, error) {
	env := piEnv{agentDir: dir}
	version, err := output(ctx, "", "pi", "--version")
	if err != nil {
		return env, fmt.Errorf("%w. Install pi, which runs the agent", err)
	}
	env.version = strings.TrimSpace(version)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return env, err
	}
	for _, name := range piFiles {
		src, err := filepath.Abs(filepath.Join(userDir, name))
		if err != nil {
			return env, err
		}
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := os.Symlink(src, filepath.Join(dir, name)); err != nil {
			return env, err
		}
	}
	return env, nil
}

// checkNoGuidance refuses a run folder under a folder with an AGENTS.md or
// a CLAUDE.md, such as the anfra checkout, because pi reads those of every
// folder above the one it runs in.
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

// runTrial sets up the trial's workspace, runs the agent on the task in it,
// scores what it left with the anfra scorer names, and keeps the repo in
// the trial's folder.
func runTrial(ctx context.Context, cfg runConfig, j trial, scorer string) trialResult {
	res := trialResult{Task: j.task.Name, Model: j.model, Arm: j.arm.Name, Trial: j.n, Dir: j.dir}
	w, err := newWorkspace(ctx, cfg, j)
	if err != nil {
		res.Checks = []checkResult{{Name: "setup", Detail: err.Error()}}
		return res
	}
	defer os.RemoveAll(w.root)
	res.Agent = runAgent(ctx, cfg, j, w)
	res.Checks = score(ctx, anfraCLI{bin: scorer, repo: w.repo}, j.task)
	res.Pass = passed(res.Checks)
	if err := keep(ctx, w.repo, filepath.Join(j.dir, "repo")); err != nil {
		fmt.Fprintln(os.Stderr, "evals: keep the trial's repo:", err)
	}
	if err := keep(ctx, filepath.Join(w.root, "anfra-home"), filepath.Join(j.dir, "anfra-home")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(os.Stderr, "evals: keep the trial's anfra logs:", err)
	}
	if err := writeJSON(filepath.Join(j.dir, "result.json"), res); err != nil {
		fmt.Fprintln(os.Stderr, "evals:", err)
	}
	return res
}

// workspace is where a trial's agent works: a folder of the temporary
// folder, named so that nothing in its path names the arm, the model or the
// run. It holds the repo, a copy of the arm's skills, and the arm's anfra,
// with an anfra folder of its own (anfra-home) for its logs.
// The trial's own folder, with its transcript, is elsewhere, so that the
// agent doesn't come across the other trials by looking around its repo.
type workspace struct {
	root, repo, skills, bin string
}

func newWorkspace(ctx context.Context, cfg runConfig, j trial) (workspace, error) {
	if err := os.MkdirAll(j.dir, 0o755); err != nil {
		return workspace{}, err
	}
	root, err := os.MkdirTemp("", "anfra-trial-")
	if err != nil {
		return workspace{}, err
	}
	w := workspace{root: root, repo: filepath.Join(root, "repo"), skills: filepath.Join(root, "skills"), bin: filepath.Join(root, "bin")}
	if err := setUpRepo(ctx, cfg.fixture, j.task, j.arm, w.repo); err != nil {
		return w, err
	}
	if err := copyTree(j.arm.Skills, w.skills); err != nil {
		return w, fmt.Errorf("copy the arm's skills: %w", err)
	}
	// A hard link, so that the arm's binary isn't copied for each trial,
	// and its path doesn't name the arm.
	binary := filepath.Join(root, "anfra-bin")
	if err := linkOrCopy(ctx, j.arm.Binary, binary); err != nil {
		return w, err
	}
	return w, writeAnfraScript(w.bin, binary, filepath.Join(root, "anfra-home"), cfg.agentEnv)
}

// keep moves a folder of the workspace into the trial's folder: the repo,
// with its .git, so that `git diff` there shows what the agent did, and
// anfra's folder, with the logs.
func keep(ctx context.Context, src, dst string) error {
	if _, err := os.Stat(src); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	_, err := output(ctx, "", "cp", "-a", src, dst)
	return err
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

// runAgent runs pi headless in the repo, and reads what it did from its
// JSON stream. Only the arm's skills and AGENTS.md, and no setting,
// extension, skill, prompt or MCP server of the user's, reach it. pi has no
// cap on turns or spending, so runAgent stops the agent at the caps itself.
func runAgent(ctx context.Context, cfg runConfig, j trial, w workspace) agentRun {
	args := []string{
		"-p", "--mode", "json",
		"--model", j.model,
		"--agent-dir", cfg.pi.agentDir,
		"--offline", "--no-session", "--no-approve",
		"--no-extensions", "--no-mcp", "--no-prompt-templates", "--no-themes",
		"--no-skills", "--skill", w.skills,
		"--tools", strings.Join(cfg.pi.tools, ","),
	}
	for _, e := range cfg.pi.extensions {
		args = append(args, "--extension", e)
	}
	args = append(args, "--", j.task.prompt())
	run := newAgentRun()
	run.workspace, run.runDir, run.checkout = w.root, cfg.runDir, cfg.checkout
	transcript, err := os.Create(filepath.Join(j.dir, "transcript.jsonl"))
	if err != nil {
		run.Outcome = "error: " + err.Error()
		return run
	}
	defer transcript.Close()
	stderr, err := os.Create(filepath.Join(j.dir, "pi.stderr"))
	if err != nil {
		run.Outcome = "error: " + err.Error()
		return run
	}
	defer stderr.Close()

	runCtx, cancel := context.WithTimeout(ctx, cfg.timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "pi", args...)
	cmd.Dir = w.repo
	cmd.Env = agentEnv(w.bin, cfg.pi.agentDir)
	cmd.Stderr = stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		run.Outcome = "error: " + err.Error()
		return run
	}
	// Its own process group, so that what the agent left running, such as
	// anfra serve, stops with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	start := time.Now()
	if err := cmd.Start(); err != nil {
		run.Outcome = "error: " + err.Error()
		return run
	}
	// Read the stream as it comes, to keep the transcript and to stop the
	// agent once it passes a cap.
	stopped := ""
	r := bufio.NewReaderSize(stdout, 1024*1024)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			_, _ = transcript.Write(line)
			run.addEvent(line)
			if stopped == "" {
				switch {
				case run.started > cfg.maxTurns:
					stopped = "error_max_turns"
				case run.CostUSD > cfg.maxBudget:
					stopped = "error_max_budget"
				}
				if stopped != "" {
					_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				}
			}
		}
		if err != nil {
			break
		}
	}
	runErr := cmd.Wait()
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	stopLeftovers(w.repo)
	run.WallSeconds = time.Since(start).Seconds()
	run.Outcome = run.outcome()
	switch {
	case stopped != "":
		run.Outcome = stopped
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		run.Outcome = "timeout"
	case run.Outcome == "" && runErr != nil:
		run.Outcome = "error: " + runErr.Error()
	case run.Outcome == "":
		run.Outcome = "no result"
	}
	return run
}

// agentEnv is the agent's environment: this process's, with the arm's
// anfra first on the PATH, and without the PI_ variables of a pi that may
// be running this one, so that its session and model don't leak in.
func agentEnv(bin, piAgentDir string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PI_") && !strings.HasPrefix(kv, "PATH=") {
			env = append(env, kv)
		}
	}
	return append(env,
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"PI_CODING_AGENT_DIR="+piAgentDir,
		"PI_OFFLINE=1",
		"ANFRA_NO_UPDATE_NOTIFIER=1",
	)
}

// stopLeftovers stops what the agent left running in the repo, such as
// anfra serve and its sidecars, which may have left the agent's process
// group, so that stopping the group misses them. It reads each process's
// working folder from /proc, so it works on Linux only.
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
