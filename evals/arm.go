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
	// Bin holds the anfra the scorer runs: a script that runs the built
	// binary with the sidecars and the docs. Each trial's agent runs a
	// script of its own, in its trial's folder.
	Bin string `json:"-"`
	// Binary is the anfra the commit builds.
	Binary string `json:"-"`
	// Skills is the folder of the commit's anfra skills, which pi loads.
	Skills string `json:"-"`
	// AgentsMD is the AGENTS.md that the commit's anfra writes in a repo
	// that has none: its anfra block.
	AgentsMD []byte `json:"-"`
}

// armEnv is what every arm's anfra runs with.
type armEnv struct {
	node, canal string // the sidecars' binaries
	docsAsset   string // the docs, for an anfra that serves them
	dir         string // the folder newAgentEnv copied them into, which the run removes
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
	a.Binary = filepath.Join(dir, "anfra-bin")
	// -trimpath, because the build's paths name the run and the arm, and
	// the binary would show them to the agent, such as in a panic.
	if _, err := output(ctx, src, "go", "build", "-trimpath", "-o", a.Binary, "./cmd/anfra"); err != nil {
		return a, fmt.Errorf("arm %s: build anfra: %w", name, err)
	}

	a.Bin = filepath.Join(dir, "bin")
	if err := writeAnfraScript(a.Bin, a.Binary, filepath.Join(dir, "anfra-home"), env); err != nil {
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
	a.Skills = filepath.Join(src, "skills", "plugins", "anfra", "skills")
	if _, err := os.Stat(filepath.Join(a.Skills, "anfra-build-data-app", "SKILL.md")); err != nil {
		return a, fmt.Errorf("arm %s has no anfra skills: %w", name, err)
	}
	return a, nil
}

// writeAnfraScript writes bin/anfra, a script that runs binary with the
// sidecars and the docs, and with home as anfra's folder (ANFRA_HOME)
// instead of ~/.anfra, which holds the user's credentials, and the logs
// of every repo, other trials' included.
func writeAnfraScript(bin, binary, home string, env armEnv) error {
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	script := fmt.Sprintf("#!/bin/sh\nexport ANFRA_HOME=%s ANFRA_NODE_BIN=%s ANFRA_CANAL_BIN=%s ANFRA_DOCS_ASSET=%s ANFRA_NO_UPDATE_NOTIFIER=1\nexec %s \"$@\"\n",
		shellQuote(home), shellQuote(env.node), shellQuote(env.canal), shellQuote(env.docsAsset), shellQuote(binary))
	return os.WriteFile(filepath.Join(bin, "anfra"), []byte(script), 0o755) //nolint:gosec // G306: a script to run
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
