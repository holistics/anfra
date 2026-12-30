// Package validate is the validate command: the repo's AML, checked.
package validate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holistics/anfra/internal/aml"
	"github.com/holistics/anfra/internal/command"
	querycmd "github.com/holistics/anfra/internal/command/query"
	"github.com/holistics/anfra/internal/repoconfig"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/apptracing"
	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/telemetry"
	"github.com/holistics/anfra/shared/templates"
)

// Validate checks the AML repo, optionally scoped to file globs.
var Validate = command.Define(command.Def[ValidateInput, aml.RepoValidation]{
	Name:     "validate",
	Short:    "Validate the AML repo, optionally scoped to file globs",
	ReadOnly: true,
	Timeout:  5 * time.Minute,
	Needs:    func(ValidateInput) command.Sidecars { return command.Sidecars{Node: true} },
	Run: func(ctx context.Context, cc command.CommandContext, in ValidateInput) (aml.RepoValidation, error) {
		if err := command.RequireSidecars(cc, command.Sidecars{Node: true}); err != nil {
			return aml.RepoValidation{}, err
		}
		v2, err := repoconfig.UseV2Compiler(cc)
		if err != nil {
			return aml.RepoValidation{}, err
		}
		res, err := aml.Validate(ctx, cc.Clients.Node, cc.Repo, in.Globs, v2)
		if v, ok := refused(err); ok {
			return aml.RepoValidation{}, apperr.EncapsulateWith(err, apperr.ValidationFailed, v.Message, apperr.Violate(v))
		}
		if err != nil {
			return res, err
		}
		// A managed repo's Data Apps were checked where they were published from.
		local, isLocal := cc.Repo.Local()
		var apps []string
		if isLocal {
			apps = dataApps(local.Dir)
			repo := compiledRepo(ctx, cc)
			res.Reports = append(res.Reports, appReports(local.Dir, apps, in.Globs, repo)...)
			res.Reports = append(res.Reports, templateReports(local.Dir, apps, in.Globs, repo.datasets())...)
		}
		if err := unmatched(in.Globs, res.Unmatched, apps, isLocal); err != nil {
			return aml.RepoValidation{}, err
		}
		var target any
		if len(in.Globs) > 0 {
			target = strings.Join(in.Globs, ",")
		}
		apptracing.SetAttributes(ctx, telemetry.Target.Is(target), telemetry.ProblemCount.Is(len(res.Diagnostics)+len(res.Reports)))
		return res, nil
	},
	Valid: func(r aml.RepoValidation) bool { return r.Valid },
})

// ValidateInput is validate's input.
type ValidateInput struct {
	Globs []string `json:"globs,omitempty" cli:"positional" maxItems:"100" doc:"globs of the files to report diagnostics for, every file by default"`
}

func (ValidateInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[ValidateInput](s)
}

// unmatched refuses the globs that selected nothing: no AML file (unmatchedAML,
// as anfra-node answers it) and, in a local repo, no Data App. Validating nothing is not a
// clean repo, and a glob that selects nothing is most often not a path at all:
// a query passed where a file was meant.
func unmatched(globs, unmatchedAML, apps []string, local bool) error {
	none := map[string]bool{}
	for _, g := range unmatchedAML {
		none[g] = true
	}
	what := "no AML file"
	if local {
		what = "no AML file or Data App"
	}
	var vs []apperr.Violation
	for i, g := range globs {
		if !none[g] || slices.ContainsFunc(apps, func(app string) bool { return selected(app, []string{g}) }) {
			continue
		}
		msg := fmt.Sprintf("%q matches %s in the repo", g, what)
		if looksLikeQuery(g) {
			msg += "; to check a query, use core.query.validate (anfra query validate)"
		}
		vs = append(vs, apperr.Violation{Field: fmt.Sprintf("globs[%d]", i), Code: "invalid", Message: msg})
	}
	if len(vs) == 0 {
		return nil
	}
	return apperr.NewWith(apperr.ValidationFailed, vs[0].Message, apperr.Violate(vs...))
}

// callRe is a name called: sum(, select(. A glob's parentheses follow an
// extglob's operator instead (@(a|b), !(x)), and its braces are alternatives
// ({a,b}), so neither alone says query.
var callRe = regexp.MustCompile(`[\p{L}\p{N}_]\(`)

// looksLikeQuery reports whether a glob is more likely AQL than a path: it has
// whitespace (explore { … }, a | b) or calls a function (sum(orders.quantity)).
// A path with a space gets the hint too; it is only a hint.
func looksLikeQuery(g string) bool {
	return strings.ContainsFunc(g, unicode.IsSpace) || callRe.MatchString(g)
}

// refused is anfra-node's refusal of a glob (one resolving outside the repo), as
// the violation of that glob.
func refused(err error) (apperr.Violation, bool) {
	e, ok := errors.AsType[*anfranode.RPCError](err)
	if !ok {
		return apperr.Violation{}, false
	}
	path, _ := e.Path()
	i, ok := strings.CutPrefix(path, "paths[")
	if !ok {
		return apperr.Violation{}, false
	}
	return apperr.Violation{Field: "globs[" + i, Code: "invalid", Message: e.Message}, true
}

// dataApps are the repo's Data App definitions, repo-relative and slash-separated.
func dataApps(dir string) []string {
	var apps []string
	_ = filepath.WalkDir(filepath.Join(dir, repoformat.AppsDir), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil //nolint:nilerr // an unreadable entry has nothing to check
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil //nolint:nilerr // not under the repo
		}
		if rel = filepath.ToSlash(rel); repoformat.DataApp(rel) {
			apps = append(apps, rel)
		}
		return nil
	})
	return apps
}

// appReports are what in the repo's Data Apps will not work in a host, as warnings: they never
// make the repo invalid. That's what repoformat.CheckApp finds, and a list of datasets
// (repoformat.AppDatasetList) that's missing, or names what isn't a dataset of the repo. A copy may
// hold only part of the repo, so a dataset it lacks is a warning too. Only the apps the globs
// select, when there are any: a glob matching the app's path, or a folder holding it.
//
// An app that writes its declaration out has it checked too (declarationIssues), and one with a
// template params block has that checked (templateParamsIssues).
func appReports(dir string, apps, globs []string, repo repoReader) []anfranode.ValidationReport {
	var reports []anfranode.ValidationReport
	warn := func(rel, msg string) { reports = append(reports, appWarning(rel, msg)) }
	for _, rel := range apps {
		if !selected(rel, globs) {
			continue
		}
		content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))) //nolint:gosec // G304: a Data App under the repo's apps/
		if err != nil {
			continue // gone since the walk saw it
		}
		for _, issue := range repoformat.CheckApp(content) {
			warn(rel, issue.String())
		}
		_, modeIssues := repoformat.AppIsMixed(content)
		for _, issue := range modeIssues {
			warn(rel, issue.String())
		}
		listed, ok := repoformat.AppDatasetList(content)
		if !ok {
			warn(rel, `It doesn't list the datasets it uses, so it can't query any. List them in its <head>, by their full names: <meta name="anfra-datasets" content="sales finance">. If it queries none, leave the content empty`)
		}
		if len(listed) > 0 {
			known := repo.datasets()
			for _, fqn := range listed {
				if known != nil && !known[fqn] {
					warn(rel, fmt.Sprintf(`It lists %q, which isn't a dataset in this folder, so querying it fails. Fix the name, or remove it from <meta name="anfra-datasets">`, fqn))
				}
			}
		}
		for _, issue := range scriptIssues(content, listed, ok, repo) {
			warn(rel, issue.String())
		}
	}
	return reports
}

// scriptIssues is what won't work in an app's declaration and template params block, and an app
// that can't load: declarationIssues, templateParamsIssues and repoformat.LoadAppIssue.
func scriptIssues(content []byte, listed []string, hasList bool, repo repoReader) []repoformat.AppIssue {
	declaration, issues := repoformat.ReadAppDeclaration(content)
	if declaration != nil {
		issues = declarationIssues(declaration, listed, hasList, repo)
	}
	if unloaded := repoformat.LoadAppIssue(content); unloaded != nil {
		issues = append(issues, *unloaded)
	}
	params, paramIssues := repoformat.ReadTemplateParams(content)
	if params != nil {
		paramIssues = templateParamsIssues(params, listed, hasList, repo)
	}
	return slices.Concat(issues, paramIssues)
}

// AppProblems is what anfra validate says won't work in each of apps, Data Apps by their content,
// keyed by path: in its app declaration and template params block, checked against the repo of cc,
// and that it can't load.
func AppProblems(ctx context.Context, cc command.CommandContext, apps map[string][]byte) map[string][]repoformat.AppIssue {
	repo := compiledRepo(ctx, cc)
	out := map[string][]repoformat.AppIssue{}
	for rel, content := range apps {
		listed, ok := repoformat.AppDatasetList(content)
		out[rel] = scriptIssues(content, listed, ok, repo)
	}
	return out
}

func appWarning(rel, msg string) anfranode.ValidationReport {
	return anfranode.ValidationReport{
		Validator: "data_app", FilePath: rel, Type: "data_app", Severity: "warning", Message: msg,
	}
}

// templateReports are what's wrong with the template blocks of the repo's installed apps, as
// warnings: what templates.CheckApp finds, and two apps that say they're the same app of one
// install, and an explorer, an app of a template without modeling, that doesn't list some of known, the
// repo's datasets. Copies are looked for among all the apps, and reported on the first that the globs select.
func templateReports(dir string, apps, globs []string, known map[string]bool) []anfranode.ValidationReport {
	var reports []anfranode.ValidationReport
	files := map[string][]byte{}
	for _, rel := range apps {
		content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))) //nolint:gosec // G304: a Data App under the repo's apps/
		if err != nil {
			continue // gone since the walk saw it
		}
		files[rel] = content
		if !selected(rel, globs) {
			continue
		}
		for _, issue := range templates.CheckApp(content) {
			reports = append(reports, appWarning(rel, issue.String()))
		}
		if unlisted := unlistedByExplorer(content, known); len(unlisted) > 0 {
			what, them := "the repo's dataset "+unlisted[0], "it"
			if len(unlisted) > 1 {
				what, them = "the repo's datasets "+strings.Join(unlisted, ", "), "them"
			}
			reports = append(reports, appWarning(rel, fmt.Sprintf(`It doesn't list %s, so it can't use %s. To let it, add %s to its <meta name="anfra-datasets">`, what, them, them)))
		}
	}
	for app, copies := range templates.InstalledApps(files) {
		i := slices.IndexFunc(copies, func(rel string) bool { return selected(rel, globs) })
		if len(copies) < 2 || i < 0 {
			continue
		}
		reports = append(reports, appWarning(copies[i], fmt.Sprintf(`These apps all say they are %s of the same template install, so anfra can't tell which one it installed: %s. Keep the <script type="application/anfra-template"> in that one, and remove it from the others`, app.File, strings.Join(copies, ", "))))
	}
	slices.SortStableFunc(reports, func(a, b anfranode.ValidationReport) int {
		return cmp.Or(cmp.Compare(a.FilePath, b.FilePath), cmp.Compare(a.Message, b.Message))
	})
	return reports
}

// unlistedByExplorer are the datasets of known that app doesn't list, when it's an explorer: an app
// installed alone from a template without modeling, which uses the datasets it's given, so its block maps
// no dataset.
func unlistedByExplorer(app []byte, known map[string]bool) []string {
	b, _ := templates.ReadAppBlock(app)
	if b == nil || !slices.Equal(b.Parts, []string{"apps"}) || len(b.Mapping.Datasets) > 0 {
		return nil
	}
	listed := repoformat.AppDatasets(app)
	var unlisted []string
	for _, d := range slices.Sorted(maps.Keys(known)) {
		if !slices.Contains(listed, d) {
			unlisted = append(unlisted, d)
		}
	}
	return unlisted
}

// repoReader reads the repo's datasets, and checks queries against them, as an app needs it.
type repoReader struct {
	// datasets is the repo's datasets, by fqn, or nil when they can't be read, as when the repo
	// doesn't compile, which validate already says.
	datasets func() map[string]bool
	// names is what an app can name in a dataset.
	names func(dataset string) (datasetNames, error)
	// checkAQL is the diagnostics of a query on a dataset, as query validate answers them.
	checkAQL func(dataset, aql string) ([]anfranode.AQLDiagnostic, error)
}

// datasetNames is what an app can name in a dataset: its models, by fqn, and what a filter can take,
// its fields, as model.field, and its metrics.
type datasetNames struct{ models, fields map[string]bool }

// compiledRepo reads the invocation's repo, each part of it once.
func compiledRepo(ctx context.Context, cc command.CommandContext) repoReader {
	type read struct {
		names datasetNames
		err   error
	}
	names := map[string]read{}
	return repoReader{
		datasets: sync.OnceValue(func() map[string]bool { return repoDatasets(ctx, cc) }),
		names: func(dataset string) (datasetNames, error) {
			got, ok := names[dataset]
			if !ok {
				got.names, got.err = readDatasetNames(ctx, cc, dataset)
				names[dataset] = got
			}
			return got.names, got.err
		},
		checkAQL: func(dataset, aql string) ([]anfranode.AQLDiagnostic, error) {
			res, err := querycmd.CheckAQL(ctx, cc, dataset, aql)
			return res.Diagnostics, err
		},
	}
}

// declarationIssues is what in an app declaration won't work, though it's written right: a dataset
// the app doesn't list, or the repo doesn't have; a field its dataset lacks; and AQL that fails its
// check. hasList is false for an app with no list, which is one problem, said once. What needs the
// repo is left out when it doesn't compile.
func declarationIssues(d *repoformat.AppDeclaration, listed []string, hasList bool, repo repoReader) []repoformat.AppIssue {
	var issues issueList
	add := issues.add
	known := repo.datasets()
	// usable is whether what's on a dataset can be checked further.
	usable := func(dataset string, path ...string) bool {
		issues.addDataset(d.Line(append(path, "dataset")...), strings.Join(path, ".")+" uses", dataset, listed, hasList, known)
		return known[dataset]
	}
	checkField := func(dataset, field string, path ...string) {
		names, err := repo.names(dataset)
		if err != nil {
			add(d.Line(path...), "%s couldn't be checked: %v", strings.Join(path, "."), err)
		} else if !names.fields[field] {
			add(d.Line(path...), "%s names %q, which isn't a field or metric of dataset %q. Run anfra show %s to see what it has", strings.Join(path, "."), field, dataset, dataset)
		}
	}

	compiled := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(d.Queries)) {
		q := d.Queries[name]
		if !usable(q.Dataset, "queries", name) {
			continue
		}
		compiled[name] = true
		diagnostics, err := repo.checkAQL(q.Dataset, q.AQL)
		if err != nil {
			add(d.AQLLine(name, 1), "queries.%s couldn't be checked: %v", name, err)
		}
		for _, g := range diagnostics {
			if g.Severity != "error" {
				continue
			}
			line := 1
			if g.Line != nil {
				line = *g.Line
			}
			add(d.AQLLine(name, line), "queries.%s doesn't work on dataset %q: %s", name, q.Dataset, strings.TrimSpace(g.Message))
		}
	}
	checkMappings := func(targets map[string]repoformat.AppliesTo, path ...string) {
		for _, query := range slices.Sorted(maps.Keys(targets)) {
			if compiled[query] {
				checkField(d.Queries[query].Dataset, targets[query].Field, append(slices.Clone(path), "appliesTo", query)...)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(d.Filters)) {
		f := d.Filters[name]
		if f.Dataset != "" && usable(f.Dataset, "filters", name) && f.Field != "" {
			checkField(f.Dataset, f.Field, "filters", name, "field")
		}
		checkMappings(f.AppliesTo, "filters", name)
	}
	for _, name := range slices.Sorted(maps.Keys(d.DateDrills)) {
		checkMappings(d.DateDrills[name].AppliesTo, "dateDrills", name)
	}
	return issues.byLine()
}

// bareNameRe is a name alone, such as revenue or orders.status, which an AQL expression isn't.
var bareNameRe = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_]*(\.[\p{L}_][\p{L}\p{N}_]*)*$`)

// templateParamsIssues is what in a template params block won't work, though it's written right: a
// dataset the app doesn't list, or the repo doesn't have, and a model or a field that none of its
// datasets has. An expression isn't checked. Models and fields are checked only when each of its
// datasets can be read, since a name can be from the one that can't.
func templateParamsIssues(b *repoformat.TemplateParams, listed []string, hasList bool, repo repoReader) []repoformat.AppIssue {
	var issues issueList
	known := repo.datasets()
	models, fields := map[string]bool{}, map[string]bool{}
	checkable := known != nil
	for _, key := range slices.Sorted(maps.Keys(b.Datasets)) {
		dataset, line := b.Datasets[key], b.Line("datasets", key)
		issues.addDataset(line, "datasets."+key+" names", dataset, listed, hasList, known)
		if !known[dataset] {
			checkable = false
			continue
		}
		names, err := repo.names(dataset)
		if err != nil {
			issues.add(line, "The names of dataset %q couldn't be checked: %v", dataset, err)
			checkable = false
			continue
		}
		maps.Copy(models, names.models)
		maps.Copy(fields, names.fields)
	}
	switch {
	case !checkable:
		return issues.byLine()
	case len(b.Datasets) == 0:
		if len(b.Models)+len(b.Fields) > 0 {
			section := "models"
			if len(b.Models) == 0 {
				section = "fields"
			}
			issues.add(b.Line(section), "The template params block names models or fields but no dataset, so they can't be checked. Add the datasets they're from to it")
		}
		return issues.byLine()
	}

	var quoted []string
	for _, dataset := range slices.Compact(slices.Sorted(maps.Values(b.Datasets))) {
		quoted = append(quoted, strconv.Quote(dataset))
	}
	datasets := strings.Join(quoted, " or ")
	for _, key := range slices.Sorted(maps.Keys(b.Models)) {
		if model := b.Models[key]; !models[model] {
			issues.add(b.Line("models", key), "models.%s names %q, which isn't a model of dataset %s. Run anfra show <dataset> to see what one has", key, model, datasets)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(b.Fields)) {
		if field := b.Fields[key]; bareNameRe.MatchString(field) && !fields[field] {
			issues.add(b.Line("fields", key), "fields.%s names %q, which isn't a field or metric of dataset %s. Run anfra show <dataset> to see what one has", key, field, datasets)
		}
	}
	return issues.byLine()
}

// issueList is what won't work in one script of an app, each issue once.
type issueList []repoformat.AppIssue

func (l *issueList) add(line int, format string, args ...any) {
	// One mistake in AQL can come as the same diagnostic many times.
	if issue := (repoformat.AppIssue{Line: line, Message: fmt.Sprintf(format, args...)}); !slices.Contains(*l, issue) {
		*l = append(*l, issue)
	}
}

// addDataset adds what keeps the app from using dataset: it isn't one the app lists, or one of known,
// the repo's. what says where it's named: "queries.trend uses". An app with no list has that said
// once, elsewhere, and known is nil when the repo's datasets can't be read.
func (l *issueList) addDataset(line int, what, dataset string, listed []string, hasList bool, known map[string]bool) {
	if hasList && !slices.Contains(listed, dataset) {
		l.add(line, `%s dataset %q, which the app doesn't list, so it can't use it. Add it to <meta name="anfra-datasets">`, what, dataset)
	}
	if known != nil && !known[dataset] {
		l.add(line, "%s dataset %q, which isn't a dataset in this folder. Fix the name", what, dataset)
	}
}

// byLine is l in the order of the lines.
func (l issueList) byLine() []repoformat.AppIssue {
	slices.SortStableFunc(l, func(a, b repoformat.AppIssue) int { return cmp.Compare(a.Line, b.Line) })
	return l
}

// readDatasetNames is what an app can name in the repo's dataset fqn.
func readDatasetNames(ctx context.Context, cc command.CommandContext, fqn string) (datasetNames, error) {
	sources, err := cc.ResolveDataSources()
	if err != nil {
		return datasetNames{}, err
	}
	res, err := aml.Show(ctx, cc.Clients.Node, cc.Repo, sources, anfranode.ShowRequest{Type: "aml.dataset", Fqn: fqn})
	if err != nil {
		return datasetNames{}, err
	}
	if res.Object.Dataset == nil || res.Object.Dataset.Models == nil {
		return datasetNames{}, fmt.Errorf("dataset %q can't be shown in full", fqn)
	}
	out := datasetNames{models: map[string]bool{}, fields: map[string]bool{}}
	for _, m := range res.Object.Dataset.Models {
		out.models[m.Fqn] = true
		for _, f := range m.Fields {
			out.fields[m.Fqn+"."+f.Name] = true
		}
	}
	for _, metric := range res.Object.Dataset.Metrics {
		out.fields[metric.Name] = true
	}
	return out, nil
}

// repoDatasets is the repo's datasets, by fqn, or nil when they can't be read.
func repoDatasets(ctx context.Context, cc command.CommandContext) map[string]bool {
	sources, err := cc.ResolveDataSources()
	if err != nil {
		return nil
	}
	res, err := aml.Show(ctx, cc.Clients.Node, cc.Repo, sources, anfranode.ShowRequest{Detail: "index"})
	if err != nil || res.Object.Repo == nil || len(res.Diagnostics) > 0 {
		return nil
	}
	out := map[string]bool{}
	for _, d := range res.Object.Repo.Datasets {
		out[d.Fqn] = true
	}
	return out
}

func selected(rel string, globs []string) bool {
	if len(globs) == 0 {
		return true
	}
	for _, g := range globs {
		g = strings.TrimSuffix(filepath.ToSlash(filepath.Clean(g)), "/")
		if ok, _ := path.Match(g, rel); ok || g == "." || strings.HasPrefix(rel, g+"/") {
			return true
		}
	}
	return false
}
