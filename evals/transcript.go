package main

import (
	"bufio"
	"cmp"
	"os"
	"regexp"
	"strings"

	"github.com/holistics/anfra/shared/jsonkit"
)

// agentRun is what an agent did in a trial, from its transcript.
type agentRun struct {
	Model         string `json:"model,omitempty"`
	ClaudeVersion string `json:"claude_version,omitempty"`
	// Outcome is how the run ended: Claude Code's result, such as "success"
	// or "error_max_turns", or "timeout".
	Outcome             string  `json:"outcome"`
	Turns               int     `json:"turns"`
	CostUSD             float64 `json:"cost_usd"`
	WallSeconds         float64 `json:"wall_seconds"`
	InputTokens         int64   `json:"input_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	// ToolCalls counts the agent's calls of each tool.
	ToolCalls map[string]int `json:"tool_calls"`
	// DocsCalls are the anfra docs commands it ran, as it wrote them.
	DocsCalls []string `json:"docs_calls"`
	// WebFetches are the pages it fetched, with curl, wget or the web-fetch
	// subagent.
	WebFetches []string `json:"web_fetches"`
	// Skills are the skills it loaded.
	Skills []string `json:"skills"`
}

// tokens is every token the run's model read or wrote.
func (r agentRun) tokens() int64 {
	return r.InputTokens + r.CacheCreationTokens + r.CacheReadTokens + r.OutputTokens
}

// docsCommand finds an `anfra docs` command in a shell command, up to the
// end of the line, a pipe, an &&, a ; or a redirection such as 2>&1.
var docsCommand = regexp.MustCompile(`anfra\s+docs\s+[^|;&\n<>]*`)

// redirectFD is the file descriptor of a redirection, such as the 2 of
// 2>&1, which docsCommand leaves at the end of a command.
var redirectFD = regexp.MustCompile(`\s+\d$`)

// fetchCommand finds a page that a shell command fetches.
var (
	fetchCommand = regexp.MustCompile(`\b(curl|wget)\b`)
	urlPattern   = regexp.MustCompile(`https?://[^\s'"|)<>]+`)
)

// transcriptEvent is the part of a stream-json line that readTranscript reads.
type transcriptEvent struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	// The init event's.
	Model         string `json:"model"`
	ClaudeVersion string `json:"claude_code_version"`
	// An assistant message's.
	Message *struct {
		Content []struct {
			Type  string         `json:"type"`
			Name  string         `json:"name"`
			Input map[string]any `json:"input"`
		} `json:"content"`
	} `json:"message"`
	// The result event's.
	NumTurns     int     `json:"num_turns"`
	TotalCostUSD float64 `json:"total_cost_usd"`
	Usage        *struct {
		InputTokens              int64 `json:"input_tokens"`
		CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
		CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
		OutputTokens             int64 `json:"output_tokens"`
	} `json:"usage"`
}

// readTranscript reads Claude Code's stream-json output. A line it can't
// read is skipped, so that a cut-off transcript still says what it can.
func readTranscript(path string) agentRun {
	run := agentRun{ToolCalls: map[string]int{}, DocsCalls: []string{}, WebFetches: []string{}, Skills: []string{}}
	f, err := os.Open(path)
	if err != nil {
		return run
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1024*1024), 64*1024*1024)
	for sc.Scan() {
		var e transcriptEvent
		if jsonkit.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		switch {
		case e.Type == "system" && e.Subtype == "init":
			run.Model, run.ClaudeVersion = e.Model, e.ClaudeVersion
		case e.Type == "assistant" && e.Message != nil:
			for _, c := range e.Message.Content {
				if c.Type == "tool_use" {
					run.addToolCall(c.Name, c.Input)
				}
			}
		case e.Type == "result":
			run.Outcome, run.Turns, run.CostUSD = e.Subtype, e.NumTurns, e.TotalCostUSD
			if e.Usage != nil {
				run.InputTokens, run.OutputTokens = e.Usage.InputTokens, e.Usage.OutputTokens
				run.CacheCreationTokens, run.CacheReadTokens = e.Usage.CacheCreationInputTokens, e.Usage.CacheReadInputTokens
			}
		}
	}
	return run
}

func (r *agentRun) addToolCall(name string, input map[string]any) {
	r.ToolCalls[name]++
	text := func(key string) string {
		s, _ := input[key].(string)
		return s
	}
	switch name {
	case "Bash":
		command := text("command")
		for _, m := range docsCommand.FindAllString(command, -1) {
			r.DocsCalls = append(r.DocsCalls, redirectFD.ReplaceAllString(strings.TrimSpace(m), ""))
		}
		if fetchCommand.MatchString(command) {
			r.WebFetches = append(r.WebFetches, urlPattern.FindAllString(command, -1)...)
		}
	case "Task":
		if text("subagent_type") == "web-fetch" {
			r.WebFetches = append(r.WebFetches, cmp.Or(strings.Join(urlPattern.FindAllString(text("prompt"), -1), " "), "web-fetch: "+oneLine(text("prompt"))))
		}
	case "Skill":
		r.Skills = append(r.Skills, cmp.Or(text("skill"), text("command")))
	}
}
