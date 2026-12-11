package main

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/holistics/anfra/shared/jsonkit"
)

// agentRun is what an agent did in a trial, from its transcript.
type agentRun struct {
	// Model is the provider and model that answered, as pi reports them,
	// such as "deepseek/deepseek-flash".
	Model string `json:"model,omitempty"`
	// Outcome is how the run ended: "success", "error_max_turns",
	// "error_max_budget", "timeout", "aborted", or "error: " and why.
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
	// WebFetches are the pages on other machines it fetched, with curl,
	// wget or web_contents.
	WebFetches []string `json:"web_fetches"`
	// WebSearches are the queries it searched the web for, with web_search.
	WebSearches []string `json:"web_searches"`
	// Skills are the skills it loaded, by reading their SKILL.md.
	Skills []string `json:"skills"`
	// Strays are the tool calls that reached another trial's workspace,
	// the run's folder or the anfra checkout, such as another trial's repo,
	// another arm's skills, or anfra's source. A trial with any may have
	// seen another agent's work, or what its arm doesn't give it.
	Strays []string `json:"strays"`

	// started counts the turns that started, which the turn cap reads
	// while the agent runs.
	started int
	// stopReason and errorMessage are the last assistant message's.
	stopReason, errorMessage string
	// workspace, runDir and checkout are the trial's workspace, the run's
	// folder and the anfra checkout, which Strays are measured against.
	workspace, runDir, checkout string
}

func newAgentRun() agentRun {
	return agentRun{ToolCalls: map[string]int{}, DocsCalls: []string{}, WebFetches: []string{}, WebSearches: []string{}, Skills: []string{}, Strays: []string{}}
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

// fetchCommand finds a page that a shell command fetches. A page on this
// machine, such as the app that anfra serve serves, isn't a web fetch.
var (
	fetchCommand = regexp.MustCompile(`\b(curl|wget)\b`)
	urlPattern   = regexp.MustCompile(`https?://[^\s'"|)<>;]+`)
	localURL     = regexp.MustCompile(`^https?://(localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\])([:/]|$)`)
)

// skillFile finds a skill's SKILL.md in a path or a shell command. Its
// group is the skill's folder, which is the skill's name.
var skillFile = regexp.MustCompile(`([\w.-]+)/SKILL\.md\b`)

// trialWorkspace finds a trial's workspace in a path or a shell command, as
// newWorkspace names it.
var trialWorkspace = regexp.MustCompile(`anfra-trial-[0-9]+`)

// piEvent is the part of a line of pi's JSON stream (`pi --mode json`) that
// the transcript reads: the end of each turn's assistant message.
type piEvent struct {
	Type    string `json:"type"`
	Message *struct {
		Role         string `json:"role"`
		Provider     string `json:"provider"`
		Model        string `json:"model"`
		StopReason   string `json:"stopReason"`
		ErrorMessage string `json:"errorMessage"`
		Content      []struct {
			Type      string         `json:"type"`
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		} `json:"content"`
		Usage *struct {
			Input      int64 `json:"input"`
			Output     int64 `json:"output"`
			CacheRead  int64 `json:"cacheRead"`
			CacheWrite int64 `json:"cacheWrite"`
			Cost       struct {
				Total float64 `json:"total"`
			} `json:"cost"`
		} `json:"usage"`
	} `json:"message"`
}

// addEvent adds a line of pi's JSON stream to what the run did.
func (r *agentRun) addEvent(line []byte) {
	var e piEvent
	if jsonkit.Unmarshal(line, &e) != nil {
		return
	}
	switch {
	case e.Type == "turn_start":
		r.started++
	case e.Type == "message_end" && e.Message != nil && e.Message.Role == "assistant":
		m := e.Message
		r.Turns++
		if m.Provider != "" && m.Model != "" {
			r.Model = m.Provider + "/" + m.Model
		}
		r.stopReason, r.errorMessage = m.StopReason, m.ErrorMessage
		if u := m.Usage; u != nil {
			r.InputTokens += u.Input
			r.OutputTokens += u.Output
			r.CacheReadTokens += u.CacheRead
			r.CacheCreationTokens += u.CacheWrite
			r.CostUSD += u.Cost.Total
		}
		for _, c := range m.Content {
			if c.Type == "toolCall" {
				r.addToolCall(c.Name, c.Arguments)
			}
		}
	}
}

// outcome is how the agent's last message ended, as far as the transcript
// says. runAgent overrides it when it stopped the agent itself.
func (r agentRun) outcome() string {
	switch r.stopReason {
	case "":
		return ""
	case "stop":
		return "success"
	case "length":
		return "error_max_output_tokens"
	case "aborted":
		return "aborted"
	case "error":
		return "error: " + oneLine(r.errorMessage)
	}
	// "toolUse": the agent stopped before it answered the tool's result.
	return "no result"
}

func (r *agentRun) addToolCall(name string, args map[string]any) {
	r.ToolCalls[name]++
	r.addStray(name, args)
	text := func(key string) string {
		s, _ := args[key].(string)
		return s
	}
	switch name {
	case "bash":
		command := text("command")
		for _, m := range docsCommand.FindAllString(command, -1) {
			r.DocsCalls = append(r.DocsCalls, redirectFD.ReplaceAllString(strings.TrimSpace(m), ""))
		}
		if fetchCommand.MatchString(command) {
			for _, u := range urlPattern.FindAllString(command, -1) {
				if !localURL.MatchString(u) {
					r.WebFetches = append(r.WebFetches, u)
				}
			}
		}
		for _, m := range skillFile.FindAllStringSubmatch(command, -1) {
			r.Skills = append(r.Skills, m[1])
		}
	case "web_contents":
		for _, u := range stringList(args["urls"]) {
			if !localURL.MatchString(u) {
				r.WebFetches = append(r.WebFetches, u)
			}
		}
	case "web_search":
		r.WebSearches = append(r.WebSearches, stringList(args["queries"])...)
	case "read":
		if path := text("path"); filepath.Base(path) == "SKILL.md" {
			r.Skills = append(r.Skills, filepath.Base(filepath.Dir(path)))
		}
	}
}

// addStray adds the call to Strays if any of its arguments names the run's
// folder, the anfra checkout, or a workspace other than the trial's own.
func (r *agentRun) addStray(name string, args map[string]any) {
	own := filepath.Base(r.workspace)
	for _, v := range args {
		s, ok := v.(string)
		if !ok {
			continue
		}
		stray := (r.runDir != "" && strings.Contains(s, r.runDir)) || (r.checkout != "" && strings.Contains(s, r.checkout))
		for _, ws := range trialWorkspace.FindAllString(s, -1) {
			stray = stray || ws != own
		}
		if stray {
			r.Strays = append(r.Strays, name+": "+oneLine(s))
			return
		}
	}
}

// stringList is a tool's argument that is a list of strings, such as
// web_search's queries. It leaves out what isn't a string.
func stringList(v any) []string {
	items, _ := v.([]any)
	var out []string
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
