package main

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/jsonkit"
)

// declarationBundle is the SDK's declaration bundle, which `pnpm build:sdk`
// writes, relative to the anfra checkout.
const declarationBundle = "web/sdk/dist/declaration.js"

// checkResult is whether one check passed, and why not.
type checkResult struct {
	Name   string `json:"name"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail,omitempty"`
}

func scoreCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("score", flag.ContinueOnError)
	bin := fs.String("anfra", "anfra", "the anfra to score with")
	name := fs.String("task", "", "the task the repo was given")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *name == "" || fs.NArg() != 1 {
		return errors.New("usage: evals score -anfra <anfra> -task <task> <repo>")
	}
	t, err := loadTask(*name)
	if err != nil {
		return err
	}
	results := score(ctx, anfraCLI{bin: *bin, repo: fs.Arg(0)}, t)
	for _, r := range results {
		mark := "pass"
		if !r.Pass {
			mark = "FAIL"
		}
		fmt.Printf("%s  %s", mark, r.Name)
		if r.Detail != "" {
			fmt.Printf(": %s", r.Detail)
		}
		fmt.Println()
	}
	return nil
}

// passed reports whether every check passed.
func passed(results []checkResult) bool {
	return !slices.ContainsFunc(results, func(r checkResult) bool { return !r.Pass })
}

// score runs every check on what the agent left in the repo. Every task gets
// three: anfra validate passes, with no warning about a Data App; the app's
// declaration is complete; and each query it declares runs. Then come the
// task's own checks.
func score(ctx context.Context, a anfraCLI, t task) []checkResult {
	results := []checkResult{a.checkValidate(ctx)}
	app, err := a.declaration(ctx, t.App)
	if err != nil {
		results = append(results, checkResult{Name: "declaration", Detail: err.Error()})
		// The other checks read the declaration.
		for _, c := range t.Checks {
			results = append(results, checkResult{Name: c.name(), Detail: "the app's declaration couldn't be read"})
		}
		return results
	}
	results = append(results, checkResult{Name: "declaration", Pass: true}, a.checkQueriesRun(ctx, app))
	for _, c := range t.Checks {
		results = append(results, a.checkOne(ctx, t, app, c))
	}
	return results
}

func (c check) name() string {
	switch {
	case c.Rows != nil && c.Rows.Query == "":
		return "rows of " + c.Rows.Expect + "'s query"
	case c.Rows != nil:
		return "rows " + c.Rows.Query
	case c.CrossFilter != nil:
		return "cross_filter from " + c.CrossFilter.From
	case c.Click != nil:
		return "click " + c.Click.Target
	default:
		return "date_drill on " + c.DateDrill.Query
	}
}

func (a anfraCLI) checkOne(ctx context.Context, t task, app declaredApp, c check) checkResult {
	r := checkResult{Name: c.name()}
	switch {
	case c.Rows != nil:
		want, err := t.expected(c.Rows)
		if err != nil {
			r.Detail = err.Error()
			return r
		}
		if c.Rows.Query == "" {
			// The reference query, in the agent's repo: it checks the
			// model the agent changed, whatever the app does.
			got, err := a.queryInput(ctx, declaredQuery{Dataset: want.Dataset, AQL: want.AQL}, want.Input)
			if err != nil {
				r.Detail = err.Error()
				return r
			}
			r.Pass, r.Detail = sameRows(table{Fields: want.Fields, Records: want.Records}, got, c.Rows.Percent)
			return r
		}
		q, ok := app.Queries[c.Rows.Query]
		if !ok {
			r.Detail = fmt.Sprintf("the app declares no query %s. It declares %s", c.Rows.Query, strings.Join(app.queryNames(), ", "))
			return r
		}
		got, err := a.query(ctx, q, app.drills(c.Rows.Query))
		if err != nil {
			r.Detail = err.Error()
			return r
		}
		r.Pass, r.Detail = sameRows(table{Fields: want.Fields, Records: want.Records}, got, c.Rows.Percent)
	case c.CrossFilter != nil:
		var missing []string
		for _, to := range c.CrossFilter.To {
			if !app.hasCrossFilter(c.CrossFilter.From, to) {
				missing = append(missing, to)
			}
		}
		r.Pass = len(missing) == 0
		if !r.Pass {
			r.Detail = "no cross-filter to " + strings.Join(missing, ", ")
		}
	case c.DateDrill != nil:
		r.Pass, r.Detail = app.checkDateDrill(*c.DateDrill)
	case c.Click != nil:
		r.Pass, r.Detail = a.checkClick(ctx, t.App, *c.Click)
	}
	return r
}

func (a anfraCLI) checkValidate(ctx context.Context) checkResult {
	r := checkResult{Name: "validate"}
	// A repo that isn't valid exits 1, and still prints its verdict.
	out, stderr, _ := a.run(ctx, "validate", "--json")
	var v struct {
		Valid   bool `json:"valid"`
		Reports []struct {
			Validator string `json:"validator"`
			Severity  string `json:"severity"`
			FilePath  string `json:"filePath"`
			Message   string `json:"message"`
		} `json:"reports"`
	}
	if err := jsonkit.Unmarshal(out, &v); err != nil {
		r.Detail = "anfra validate failed: " + errorMessage(stderr)
		return r
	}
	var problems []string
	for _, rep := range v.Reports {
		if rep.Severity == "error" || rep.Validator == "data_app" {
			problems = append(problems, fmt.Sprintf("%s: %s", rep.FilePath, oneLine(rep.Message)))
		}
	}
	r.Pass = v.Valid && len(problems) == 0
	if !r.Pass {
		r.Detail = cmp.Or(strings.Join(problems, "; "), "the repo isn't valid")
	}
	return r
}

func (a anfraCLI) checkQueriesRun(ctx context.Context, app declaredApp) checkResult {
	r := checkResult{Name: "queries run"}
	var failed []string
	for _, name := range app.queryNames() {
		if _, err := a.query(ctx, app.Queries[name], app.drills(name)); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", name, err))
		}
	}
	r.Pass = len(failed) == 0
	r.Detail = strings.Join(failed, "; ")
	return r
}

// declaredApp is the first app a Data App's definition creates, as the SDK
// declares it.
type declaredApp struct {
	Queries    map[string]declaredQuery `json:"queries"`
	DateDrills map[string]struct {
		Default string `json:"default"`
	} `json:"dateDrills"`
	Mappings []mapping `json:"mappings"`
}

type declaredQuery struct {
	Dataset string `json:"dataset"`
	AQL     string `json:"aql"`
}

// mapping is an edge of the app: a control or a query's selection, to a query.
type mapping struct {
	Kind  string `json:"kind"`
	Field string `json:"field"`
	From  struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"from"`
	To struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"to"`
}

func (app declaredApp) queryNames() []string {
	names := make([]string, 0, len(app.Queries))
	for name := range app.Queries {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (app declaredApp) hasCrossFilter(from, to string) bool {
	return slices.ContainsFunc(app.Mappings, func(m mapping) bool {
		return m.Kind == "crossFilter" && m.From.Name == from && m.To.Name == to
	})
}

// dateDrill is a date drill's grain on a field, as anfra query's input takes it.
type dateDrill struct {
	Field string `json:"field"`
	Grain string `json:"grain"`
}

// drills are the grains that the date drills mapped to a query open on.
func (app declaredApp) drills(query string) []dateDrill {
	var out []dateDrill
	for _, m := range app.Mappings {
		if m.From.Kind != "dateDrill" || m.To.Name != query {
			continue
		}
		if grain := app.DateDrills[m.From.Name].Default; grain != "" {
			out = append(out, dateDrill{Field: m.Field, Grain: grain})
		}
	}
	return out
}

func (app declaredApp) checkDateDrill(c dateDrillCheck) (bool, string) {
	var drills []string
	for _, m := range app.Mappings {
		if m.From.Kind == "dateDrill" && m.To.Name == c.Query {
			drills = append(drills, m.From.Name)
		}
	}
	if len(drills) == 0 {
		return false, "no date drill is mapped to " + c.Query
	}
	if c.Only && len(drills) > 1 {
		return false, fmt.Sprintf("several date drills are mapped to %s: %s", c.Query, strings.Join(drills, ", "))
	}
	drill := drills[0]
	if got := app.DateDrills[drill].Default; got != c.Default {
		return false, fmt.Sprintf("date drill %s opens on %q, not %q", drill, got, c.Default)
	}
	if c.Only {
		for _, m := range app.Mappings {
			if m.From.Kind == "dateDrill" && m.From.Name == drill && m.To.Name != c.Query {
				return false, fmt.Sprintf("date drill %s is mapped to %s too", drill, m.To.Name)
			}
		}
	}
	return true, ""
}

// anfraCLI runs one anfra in one repo.
type anfraCLI struct{ bin, repo string }

func (a anfraCLI) run(ctx context.Context, args ...string) (stdout, stderr []byte, err error) {
	cmd := exec.CommandContext(ctx, a.bin, append(args, "--non-interactive")...) //nolint:gosec // G204: the anfra under test
	cmd.Dir = a.repo
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	return out.Bytes(), errOut.Bytes(), err
}

// table is a query's rows, as anfra query --json returns them.
type table struct {
	Fields  []string `json:"fields"`
	Records [][]any  `json:"records"`
}

// query runs a declared query at its date drills' grains, with no other
// control set: the state the app opens in.
func (a anfraCLI) query(ctx context.Context, q declaredQuery, drills []dateDrill) (table, error) {
	var input any
	if len(drills) > 0 {
		input = map[string]any{"dateDrills": drills}
	}
	return a.queryInput(ctx, q, input)
}

// queryInput runs a query with anfra query's input, if any.
func (a anfraCLI) queryInput(ctx context.Context, q declaredQuery, input any) (table, error) {
	args := []string{"query", "-d", q.Dataset, q.AQL, "--json"}
	if input != nil {
		b, err := jsonkit.Marshal(input)
		if err != nil {
			return table{}, err
		}
		args = append(args, "--input", string(b))
	}
	out, stderr, err := a.run(ctx, args...)
	if err != nil {
		return table{}, errors.New(errorMessage(stderr))
	}
	var res struct {
		Result table `json:"result"`
	}
	if err := jsonkit.Unmarshal(out, &res); err != nil {
		return table{}, fmt.Errorf("read anfra query's answer: %w", err)
	}
	return res.Result, nil
}

// declaration reads the Data App at path in the repo, as the SDK declares
// it, against the repo's datasets.
func (a anfraCLI) declaration(ctx context.Context, path string) (declaredApp, error) {
	definition, err := os.ReadFile(filepath.Join(a.repo, path))
	if err != nil {
		return declaredApp{}, err
	}
	datasets, err := a.datasets(ctx)
	if err != nil {
		return declaredApp{}, err
	}
	reader, err := declarationReader()
	if err != nil {
		return declaredApp{}, err
	}
	res, err := reader.Read(ctx, definition, datasets)
	if err != nil {
		return declaredApp{}, err
	}
	if !res.Complete() {
		var problems []string
		for _, p := range res.Problems {
			problems = append(problems, fmt.Sprintf("%s at line %d: %s", p.Kind, p.Line, oneLine(p.Message)))
		}
		return declaredApp{}, errors.New(strings.Join(problems, "; "))
	}
	b, err := jsonkit.Marshal(res.Apps[0])
	if err != nil {
		return declaredApp{}, err
	}
	var app declaredApp
	if err := jsonkit.Unmarshal(b, &app); err != nil {
		return declaredApp{}, fmt.Errorf("read the app's declaration: %w", err)
	}
	return app, nil
}

// datasets are the repo's datasets, each with its models and fields.
func (a anfraCLI) datasets(ctx context.Context) ([]anfranode.ShowDataset, error) {
	out, stderr, err := a.run(ctx, "show", "--json")
	if err != nil {
		return nil, fmt.Errorf("anfra show: %s", errorMessage(stderr))
	}
	var outline struct {
		Object struct {
			Datasets []anfranode.ShowDataset `json:"datasets"`
		} `json:"object"`
	}
	if err := jsonkit.Unmarshal(out, &outline); err != nil {
		return nil, fmt.Errorf("read anfra show's answer: %w", err)
	}
	var datasets []anfranode.ShowDataset
	for _, d := range outline.Object.Datasets {
		out, stderr, err := a.run(ctx, "show", d.Fqn, "--json")
		if err != nil {
			return nil, fmt.Errorf("anfra show %s: %s", d.Fqn, errorMessage(stderr))
		}
		var shown struct {
			Object anfranode.ShowDataset `json:"object"`
		}
		if err := jsonkit.Unmarshal(out, &shown); err != nil {
			return nil, fmt.Errorf("read anfra show %s's answer: %w", d.Fqn, err)
		}
		datasets = append(datasets, shown.Object)
	}
	return datasets, nil
}

var declarationReader = sync.OnceValues(func() (*appdeclaration.Reader, error) {
	bundle, err := os.ReadFile(declarationBundle)
	if err != nil {
		return nil, fmt.Errorf("%w. Build the SDK with `pnpm build:sdk`", err)
	}
	return appdeclaration.NewReader(bundle)
})

// errorMessage is the message of the first error that anfra wrote to stderr
// with --json, or stderr itself.
func errorMessage(stderr []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(stderr))
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		var line struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if jsonkit.Unmarshal(sc.Bytes(), &line) == nil && line.Error != nil {
			return oneLine(line.Error.Message)
		}
	}
	return cmp.Or(oneLine(string(stderr)), "it failed, and wrote nothing")
}

// oneLine is s on one line, cut to 300 characters.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return s
}
