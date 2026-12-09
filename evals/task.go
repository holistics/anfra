package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/holistics/anfra/shared/jsonkit"
)

// tasksDir holds a folder per task, relative to the anfra checkout.
const tasksDir = "evals/tasks"

// unattended ends every task's prompt: the agent runs headless, so it must
// not wait for a person.
const unattended = "\nYou're running unattended: no one can answer a question, open a browser or click through " +
	"the app. Make reasonable assumptions instead of asking, and check your work with anfra's commands.\n"

// task is a folder of tasksDir: task.yml, and setup/, files copied over the
// fixture before the agent starts.
type task struct {
	Name string `yaml:"-"`
	Dir  string `yaml:"-"`
	// Needs says which doc the task needs, for the report.
	Needs  string `yaml:"needs"`
	Prompt string `yaml:"prompt"`
	// App is the Data App the task changes, relative to the repo.
	App    string  `yaml:"app"`
	Checks []check `yaml:"checks"`
}

// check is one of a task's own checks, besides the ones every task gets.
// Exactly one of its fields is set.
type check struct {
	// Rows: the query returns the rows of a file, as a reference query
	// returned them (expected.json).
	Rows *rowsCheck `yaml:"rows"`
	// CrossFilter: the app maps a cross-filter from a query to each of others.
	CrossFilter *crossFilterCheck `yaml:"cross_filter"`
	// DateDrill: a date drill is mapped to the query, and opens on a grain.
	DateDrill *dateDrillCheck `yaml:"date_drill"`
	// Click: a click on the app in a browser makes queries run again with
	// a condition or a filter.
	Click *clickCheck `yaml:"click"`
}

type rowsCheck struct {
	// Query is the app's query to run. Without it, the check runs the
	// expected file's reference query in the repo instead.
	Query  string `yaml:"query"`
	Expect string `yaml:"expect"`
	// Percent: a share may be a fraction or a percentage, rounded to one
	// decimal place.
	Percent bool `yaml:"percent"`
}

type crossFilterCheck struct {
	From string   `yaml:"from"`
	To   []string `yaml:"to"`
}

type dateDrillCheck struct {
	Query   string `yaml:"query"`
	Default string `yaml:"default"`
	// Only: the drill is mapped to this query alone, and no other drill is.
	Only bool `yaml:"only"`
}

// expectedRows is a task's expected.json: a reference query and its rows.
type expectedRows struct {
	// Dataset is the reference query's dataset: ecommerce if empty.
	Dataset string   `json:"dataset,omitempty"`
	AQL     string   `json:"aql"`
	Input   any      `json:"input,omitempty"`
	Fields  []string `json:"fields"`
	Records [][]any  `json:"records"`
}

// loadTasks loads the named tasks, or every task if names is empty.
func loadTasks(names []string) ([]task, error) {
	if len(names) == 0 {
		entries, err := os.ReadDir(tasksDir)
		if err != nil {
			return nil, fmt.Errorf("read the tasks (run evals from the root of the anfra checkout): %w", err)
		}
		for _, e := range entries {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
	}
	var tasks []task
	for _, name := range names {
		t, err := loadTask(name)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	return tasks, nil
}

func loadTask(name string) (task, error) {
	dir := filepath.Join(tasksDir, name)
	data, err := os.ReadFile(filepath.Join(dir, "task.yml"))
	if err != nil {
		return task{}, fmt.Errorf("task %s: %w", name, err)
	}
	var t task
	if err := yaml.UnmarshalWithOptions(data, &t, yaml.Strict()); err != nil {
		return task{}, fmt.Errorf("task %s: %w", name, err)
	}
	t.Name, t.Dir = name, dir
	if t.App == "" {
		t.App = "apps/ecommerce/overview.html"
	}
	if strings.TrimSpace(t.Prompt) == "" {
		return task{}, fmt.Errorf("task %s has no prompt", name)
	}
	for i, c := range t.Checks {
		set := 0
		for _, ok := range []bool{c.Rows != nil, c.CrossFilter != nil, c.DateDrill != nil, c.Click != nil} {
			if ok {
				set++
			}
		}
		if set != 1 {
			return task{}, fmt.Errorf("task %s: check %d must be one of rows, cross_filter, date_drill and click", name, i+1)
		}
		if c.Click != nil && (c.Click.Target == "" || c.Click.Filtered < 1 || (len(c.Click.At) != 0 && len(c.Click.At) != 2)) {
			return task{}, fmt.Errorf("task %s: check %d: a click needs a target, filtered of at least 1, and at as [x, y] if set", name, i+1)
		}
	}
	return t, nil
}

// prompt is what the agent is asked.
func (t task) prompt() string { return strings.TrimRight(t.Prompt, "\n") + "\n" + unattended }

// expected reads a rows check's file.
func (t task) expected(c *rowsCheck) (expectedRows, error) {
	data, err := os.ReadFile(filepath.Join(t.Dir, c.Expect))
	if err != nil {
		return expectedRows{}, err
	}
	var e expectedRows
	if err := jsonkit.Unmarshal(data, &e); err != nil {
		return expectedRows{}, fmt.Errorf("%s: %w", c.Expect, err)
	}
	if e.Dataset == "" {
		e.Dataset = "ecommerce"
	}
	return e, nil
}

// splitList splits a comma-separated flag, dropping empty items.
func splitList(s string) []string {
	return slices.DeleteFunc(strings.Split(s, ","), func(item string) bool { return strings.TrimSpace(item) == "" })
}
