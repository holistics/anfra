package usagestats

import (
	"os"
	"runtime"
	"strings"

	"github.com/holistics/anfra/internal/envflag"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/shared/usagestats"
)

// ProcessEnvironment is where this process runs, and what ran it.
func ProcessEnvironment() usagestats.Environment {
	env := ServerEnvironment()
	env.Agent, env.Trigger = agentOf(os.Getenv), "user"
	if FromHook() {
		env.Trigger = "hook"
	}
	return env
}

// ServerEnvironment is ProcessEnvironment without what ran it, for what a
// server records about its callers: its own variables say who started the
// server, not who calls it.
func ServerEnvironment() usagestats.Environment {
	return usagestats.Environment{
		AnfraVersion: meta.Version, OS: runtime.GOOS, Arch: runtime.GOARCH,
		CI: inCI(), Container: inContainer(), Internal: envflag.On(envflag.Internal),
	}
}

// FromHook reports whether the anfra skills' hooks run this anfra.
func FromHook() bool { return os.Getenv("ANFRA_TRIGGER") == "hook" }

func inCI() bool { return os.Getenv("CI") != "" }

func inContainer() bool {
	if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		return true
	}
	_, err := os.Stat("/.dockerenv")
	return err == nil
}

// agentOf is the coding agent that runs this command, from the variables agents
// set; "" when none is found. The first match wins: a name given outright, a
// variable set only for the command, one inherited from the agent's session, then
// the tool the agent runs in.
func agentOf(getenv func(string) string) string {
	set := func(name string) bool { return getenv(name) != "" }
	is := func(name, value string) bool { return getenv(name) == value }
	switch {
	case set("ANFRA_AGENT"):
		return AgentNamed(getenv("ANFRA_AGENT"))

	case is("CODEX_CI", "1"):
		return "codex"
	case is("GEMINI_CLI", "1"):
		return "gemini"
	case is("COPILOT_CLI", "1"), set("COPILOT_AGENT_SESSION_ID"):
		return "copilot"
	case is("OPENCODE", "1") && !set("OPENCODE_TERMINAL"):
		return "opencode"
	case set("AGENT_DISPLAY_OUT") && set("AGENT_CONTEXT_OUT"):
		return "kiro"

	case set("AI_AGENT"):
		return AgentNamed(getenv("AI_AGENT"))

	case is("COPILOT_AGENT", "1"):
		return "copilot"
	case is("CURSOR_AGENT", "1"):
		return "cursor"
	case is("CLINE_ACTIVE", "true"):
		return "cline"
	case is("AGENT", "amp"):
		return "amp"
	case is("CLAUDE_CODE_CHILD_SESSION", "1"):
		return "claude_code"

	case set("OZ_RUN_ID"), set("WARP_RUN_ID"):
		return "warp"
	}
	return ""
}

// agentNames are other names agents go by, in variables or as MCP clients.
var agentNames = map[string]string{
	"claude":                      "claude_code",
	"claudeai":                    "claude_ai",
	"codex_cli":                   "codex",
	"codex_mcp_client":            "codex",
	"cursor_cli":                  "cursor",
	"cursor_vscode":               "cursor",
	"gemini_cli":                  "gemini",
	"gemini_cli_mcp_client":       "gemini",
	"github_copilot":              "copilot",
	"github_copilot_cli":          "copilot",
	"github_copilot_vscode_agent": "copilot",
	"kiro_cli":                    "kiro",
	"warp_oz":                     "warp",
}

// AgentNamed is the listed agent that a name given by one means, "" for no
// name, and usagestats.Other for one not listed. A name may carry a version and
// a suffix, as Claude Code's does: claude-code_2-1-353_agent, or codex@1.2.
func AgentNamed(raw string) string {
	name, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(raw)), "@")
	if name == "" {
		return ""
	}
	name = strings.TrimSuffix(strings.NewReplacer("-", "_", " ", "_").Replace(name), "_agent")
	// Then without each part from the end, for a version.
	for n := name; n != ""; {
		if known, ok := agentNames[n]; ok {
			return known
		}
		for _, a := range usagestats.List("agents") {
			if n == a {
				return a
			}
		}
		i := strings.LastIndex(n, "_")
		if i < 0 || strings.Trim(name[i+1:], "0123456789_.") != "" {
			break // what's left out is no version
		}
		n = n[:i]
	}
	return usagestats.Other
}
