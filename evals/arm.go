package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// arm is anfra as one commit builds it, with that commit's skills and
// AGENTS.md block.
type arm struct {
	Name   string `json:"name"`
	Ref    string `json:"ref"`
	Commit string `json:"commit"`
	// Bin holds the anfra the agent runs: a script that runs the built
	// binary with the sidecars and the docs.
	Bin string `json:"-"`
	// Plugin is the commit's anfra plugin for Claude Code, with its skills.
	Plugin string `json:"-"`
	// AgentsMD is the AGENTS.md that the commit's anfra writes in a repo
	// that has none: its anfra block.
	AgentsMD []byte `json:"-"`
}

// armEnv is what every arm's anfra runs with.
type armEnv struct {
	node, canal string // the sidecars' binaries
	docsAsset   string // the docs, for an anfra that serves them
}

// webApp is the web app that anfra serve embeds, relative to the anfra
// checkout.
const webApp = "internal/appserve/dist"

// writeAgentsMD writes the anfra block into the folder named by its
// argument, with the commit's own code.
const writeAgentsMD = `package main

import (
	"os"

	"github.com/holistics/anfra/internal/agents"
)

func main() {
	if _, _, err := agents.WriteBlock(os.Args[1]); err != nil {
		panic(err)
	}
}
`

// prepareArm builds the arm at ref into dir: the commit's files in src/,
// its anfra, and bin/anfra, which runs it.
func prepareArm(ctx context.Context, dir, name, ref string, env armEnv) (arm, error) {
	a := arm{Name: name, Ref: ref}
	commit, err := output(ctx, "", "git", "rev-parse", "--verify", ref+"^{commit}")
	if err != nil {
		return a, fmt.Errorf("arm %s: %w", name, err)
	}
	a.Commit = strings.TrimSpace(commit)
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		return a, err
	}
	if _, err := output(ctx, "", "sh", "-c", `git archive "$1" | tar -x -C "$2"`, "sh", a.Commit, src); err != nil {
		return a, fmt.Errorf("arm %s: extract %s: %w", name, a.Commit, err)
	}
	// The web app isn't in git: `pnpm build:web` writes it. Without it,
	// anfra serve can't open a Data App, which the click check needs. It
	// comes from this checkout, so every arm serves the same web app and
	// SDK; the arms differ in the docs, not in the SDK.
	if _, err := os.Stat(filepath.Join(webApp, "index.html")); err != nil {
		return a, fmt.Errorf("arm %s: %w. Build the web app with `pnpm build:web`", name, err)
	}
	if err := copyTree(webApp, filepath.Join(src, webApp)); err != nil {
		return a, fmt.Errorf("arm %s: copy the web app: %w", name, err)
	}
	binary := filepath.Join(dir, "anfra-bin")
	if _, err := output(ctx, src, "go", "build", "-o", binary, "./cmd/anfra"); err != nil {
		return a, fmt.Errorf("arm %s: build anfra: %w", name, err)
	}

	a.Bin = filepath.Join(dir, "bin")
	if err := os.MkdirAll(a.Bin, 0o755); err != nil {
		return a, err
	}
	script := fmt.Sprintf("#!/bin/sh\nexport ANFRA_NODE_BIN=%s ANFRA_CANAL_BIN=%s ANFRA_DOCS_ASSET=%s ANFRA_NO_UPDATE_NOTIFIER=1\nexec %s \"$@\"\n",
		shellQuote(env.node), shellQuote(env.canal), shellQuote(env.docsAsset), shellQuote(binary))
	if err := os.WriteFile(filepath.Join(a.Bin, "anfra"), []byte(script), 0o755); err != nil { //nolint:gosec // G306: a script to run
		return a, err
	}

	writer := filepath.Join(src, "cmd", "evals-agentsmd")
	if err := os.MkdirAll(writer, 0o755); err != nil {
		return a, err
	}
	if err := os.WriteFile(filepath.Join(writer, "main.go"), []byte(writeAgentsMD), 0o600); err != nil {
		return a, err
	}
	empty := filepath.Join(dir, "agentsmd")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		return a, err
	}
	if _, err := output(ctx, src, "go", "run", "./cmd/evals-agentsmd", empty); err != nil {
		return a, fmt.Errorf("arm %s: write the AGENTS.md block: %w", name, err)
	}
	if a.AgentsMD, err = os.ReadFile(filepath.Join(empty, "AGENTS.md")); err != nil {
		return a, err
	}
	a.Plugin = filepath.Join(src, "skills", "plugins", "anfra")
	if _, err := os.Stat(filepath.Join(a.Plugin, ".claude-plugin", "plugin.json")); err != nil {
		return a, fmt.Errorf("arm %s has no anfra plugin for Claude Code: %w", name, err)
	}
	return a, nil
}

// output runs a command in dir, and returns its stdout. Its error holds
// what it wrote to stderr.
func output(ctx context.Context, dir, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, oneLine(errOut.String()))
	}
	return out.String(), nil
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
