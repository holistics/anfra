package main

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/holistics/anfra/shared/jsonkit"
)

func reportCommand(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: evals report <run folder>")
	}
	results, err := readResults(filepath.Join(args[0], "results.jsonl"))
	if err != nil {
		return err
	}
	report := renderReport(results)
	fmt.Print(report)
	return os.WriteFile(filepath.Join(args[0], "report.md"), []byte(report), 0o600) //nolint:gosec // G703: the developer names the run folder
}

func readResults(path string) ([]trialResult, error) {
	f, err := os.Open(path) //nolint:gosec // G703: the developer names the run folder
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var results []trialResult
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		var r trialResult
		if err := jsonkit.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		results = append(results, r)
	}
	return results, sc.Err()
}

// summary is the mean of some trials.
type summary struct {
	trials, passes                              int
	turns, cost, tokens, minutes, docs, fetches float64
	docsBy                                      map[string]int
	outcomes                                    map[string]int
}

func summarize(results []trialResult) summary {
	s := summary{docsBy: map[string]int{}, outcomes: map[string]int{}}
	for _, r := range results {
		s.trials++
		if r.Pass {
			s.passes++
		}
		s.turns += float64(r.Agent.Turns)
		s.cost += r.Agent.CostUSD
		s.tokens += float64(r.Agent.tokens())
		s.minutes += r.Agent.WallSeconds / 60
		s.docs += float64(len(r.Agent.DocsCalls))
		s.fetches += float64(len(r.Agent.WebFetches))
		s.outcomes[r.Agent.Outcome]++
		for _, c := range r.Agent.DocsCalls {
			if f := strings.Fields(c); len(f) > 2 {
				s.docsBy[f[2]]++
			}
		}
	}
	if s.trials > 0 {
		n := float64(s.trials)
		s.turns, s.cost, s.tokens, s.minutes, s.docs, s.fetches = s.turns/n, s.cost/n, s.tokens/n, s.minutes/n, s.docs/n, s.fetches/n
	}
	return s
}

const summaryHeader = "| %s | Passed | Turns | Cost | Tokens | Minutes | `anfra docs` calls | Web fetches |\n|---|---|---|---|---|---|---|---|\n"

func (s summary) row(name string) string {
	return fmt.Sprintf("| %s | %d of %d | %.1f | $%.2f | %.0fk | %.1f | %.1f | %.1f |\n",
		name, s.passes, s.trials, s.turns, s.cost, s.tokens/1000, s.minutes, s.docs, s.fetches)
}

// renderReport is the run's results in markdown: each arm overall, then each
// task in each arm, then what failed. Turns, cost, tokens, minutes and calls
// are means per trial.
func renderReport(results []trialResult) string {
	var arms, tasks []string
	for _, r := range results {
		if !slices.Contains(arms, r.Arm) {
			arms = append(arms, r.Arm)
		}
		if !slices.Contains(tasks, r.Task) {
			tasks = append(tasks, r.Task)
		}
	}
	slices.Sort(tasks)
	filter := func(keep func(trialResult) bool) []trialResult {
		var out []trialResult
		for _, r := range results {
			if keep(r) {
				out = append(out, r)
			}
		}
		return out
	}

	var b strings.Builder
	b.WriteString("# Agent evals\n\nTurns, cost, tokens, minutes and calls are means per trial.\n\n## Arms\n\n")
	fmt.Fprintf(&b, summaryHeader, "Arm")
	for _, a := range arms {
		b.WriteString(summarize(filter(func(r trialResult) bool { return r.Arm == a })).row(a))
	}
	b.WriteString("\n## Tasks\n\n")
	fmt.Fprintf(&b, summaryHeader, "Task, arm")
	for _, t := range tasks {
		for _, a := range arms {
			b.WriteString(summarize(filter(func(r trialResult) bool { return r.Task == t && r.Arm == a })).row(t + ", " + a))
		}
	}

	b.WriteString("\n## How the runs ended, and how they used `anfra docs`\n\n| Arm | Outcomes | `anfra docs` calls by command |\n|---|---|---|\n")
	for _, a := range arms {
		s := summarize(filter(func(r trialResult) bool { return r.Arm == a }))
		fmt.Fprintf(&b, "| %s | %s | %s |\n", a, counts(s.outcomes), counts(s.docsBy))
	}

	failed := filter(func(r trialResult) bool { return !r.Pass })
	if len(failed) > 0 {
		b.WriteString("\n## Failures\n\n")
		for _, r := range failed {
			var why []string
			for _, c := range r.Checks {
				if !c.Pass {
					why = append(why, fmt.Sprintf("%s (%s)", c.Name, cmp.Or(c.Detail, "failed")))
				}
			}
			fmt.Fprintf(&b, "- %s, %s #%d, %s: %s\n", r.Task, r.Arm, r.Trial, r.Agent.Outcome, strings.Join(why, "; "))
		}
	}
	return b.String()
}

// counts is a map's counts, as "key: n", largest first.
func counts(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		if m[a] != m[b] {
			return m[b] - m[a]
		}
		return strings.Compare(a, b)
	})
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %d", k, m[k]))
	}
	return cmp.Or(strings.Join(parts, ", "), "none")
}
