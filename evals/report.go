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
	report := renderReport(results, readRunOrder(filepath.Join(args[0], "run.json")))
	fmt.Print(report)
	return os.WriteFile(filepath.Join(args[0], "report.md"), []byte(report), 0o600) //nolint:gosec // G703: the developer names the run folder
}

// runOrder is the order a run named its models and arms in, which the
// report keeps.
type runOrder struct {
	Models []string `json:"models"`
	Arms   []struct {
		Name string `json:"name"`
	} `json:"arms"`
}

// readRunOrder reads a run's order from its run.json. Without one, the
// report orders models and arms as its trials finished.
func readRunOrder(path string) runOrder {
	var o runOrder
	if data, err := os.ReadFile(path); err == nil { //nolint:gosec // G703: the developer names the run folder
		_ = jsonkit.Unmarshal(data, &o)
	}
	return o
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
	strays                                      int // trials that reached another trial, the run's folder or the checkout
	turns, cost, tokens, minutes, docs, fetches float64
	searches                                    float64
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
		s.searches += float64(len(r.Agent.WebSearches))
		s.outcomes[r.Agent.Outcome]++
		if len(r.Agent.Strays) > 0 {
			s.strays++
		}
		for _, c := range r.Agent.DocsCalls {
			if f := strings.Fields(c); len(f) > 2 {
				s.docsBy[f[2]]++
			}
		}
	}
	if s.trials > 0 {
		n := float64(s.trials)
		s.turns, s.cost, s.tokens, s.minutes, s.docs, s.fetches = s.turns/n, s.cost/n, s.tokens/n, s.minutes/n, s.docs/n, s.fetches/n
		s.searches /= n
	}
	return s
}

// summaryColumns are the columns of a summary's row, after the columns
// that say what it summarizes.
var summaryColumns = []string{"Passed", "Turns", "Cost", "Tokens", "Minutes", "`anfra docs` calls", "Web fetches", "Web searches"}

func (s summary) cells() []string {
	return []string{
		fmt.Sprintf("%d of %d", s.passes, s.trials), fmt.Sprintf("%.1f", s.turns), fmt.Sprintf("$%.2f", s.cost),
		fmt.Sprintf("%.0fk", s.tokens/1000), fmt.Sprintf("%.1f", s.minutes), fmt.Sprintf("%.1f", s.docs), fmt.Sprintf("%.1f", s.fetches), fmt.Sprintf("%.1f", s.searches),
	}
}

// markdownTable writes a markdown table.
func markdownTable(b *strings.Builder, header []string, rows [][]string) {
	line := func(cells []string) { fmt.Fprintf(b, "| %s |\n", strings.Join(cells, " | ")) }
	line(header)
	line(slices.Repeat([]string{"---"}, len(header)))
	for _, r := range rows {
		line(r)
	}
}

// modelOf is the model a trial ran, as the run named it. A trial from
// before runs named their models has the one its transcript reported.
func modelOf(r trialResult) string { return cmp.Or(r.Model, r.Agent.Model, "unknown") }

// renderReport is the run's results in markdown: each model in each arm,
// then which tasks each passed, then each task in detail, then what failed.
// Turns, cost, tokens, minutes and calls are means per trial.
func renderReport(results []trialResult, order runOrder) string {
	var models, arms, tasks []string
	for _, r := range results {
		if !slices.Contains(order.Models, modelOf(r)) {
			order.Models = nil
		}
	}
	models = append(models, order.Models...)
	for _, a := range order.Arms {
		arms = append(arms, a.Name)
	}
	for _, r := range results {
		if m := modelOf(r); !slices.Contains(models, m) {
			models = append(models, m)
		}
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
	of := func(task, model, arm string) []trialResult {
		return filter(func(r trialResult) bool {
			return (task == "" || r.Task == task) && (model == "" || modelOf(r) == model) && (arm == "" || r.Arm == arm)
		})
	}

	var b strings.Builder
	b.WriteString("# Agent evals\n\nTurns, cost, tokens, minutes and calls are means per trial.\n\n## Models and arms\n\n")
	var rows [][]string
	for _, m := range models {
		for _, a := range arms {
			rows = append(rows, append([]string{m, a}, summarize(of("", m, a)).cells()...))
		}
	}
	markdownTable(&b, append([]string{"Model", "Arm"}, summaryColumns...), rows)

	b.WriteString("\n## Passed, by task\n\nThe trials that passed, of those run.\n\n")
	rows = nil
	for _, t := range tasks {
		for _, m := range models {
			row := []string{t, m}
			for _, a := range arms {
				s := summarize(of(t, m, a))
				row = append(row, fmt.Sprintf("%d of %d", s.passes, s.trials))
			}
			rows = append(rows, row)
		}
	}
	markdownTable(&b, append([]string{"Task", "Model"}, arms...), rows)

	b.WriteString("\n## Tasks\n\n")
	rows = nil
	for _, t := range tasks {
		for _, m := range models {
			for _, a := range arms {
				rows = append(rows, append([]string{t, m, a}, summarize(of(t, m, a)).cells()...))
			}
		}
	}
	markdownTable(&b, append([]string{"Task", "Model", "Arm"}, summaryColumns...), rows)

	b.WriteString("\n## How the runs ended, and how they used `anfra docs`\n\n")
	rows = nil
	for _, m := range models {
		for _, a := range arms {
			s := summarize(of("", m, a))
			rows = append(rows, []string{m, a, counts(s.outcomes), counts(s.docsBy), fmt.Sprintf("%d of %d", s.strays, s.trials)})
		}
	}
	markdownTable(&b, []string{"Model", "Arm", "Outcomes", "`anfra docs` calls by command", "Reached outside its workspace"}, rows)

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
			fmt.Fprintf(&b, "- %s, %s, %s #%d, %s: %s\n", r.Task, modelOf(r), r.Arm, r.Trial, r.Agent.Outcome, strings.Join(why, "; "))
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
