package main

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/shared/templates"
)

// templateAddResult is add's result.
type templateAddResult struct {
	Message     string        `json:"message" doc:"the outcome, in a sentence"`
	Install     string        `json:"install,omitempty" doc:"the install's ID, written in the template block of each of its apps, by which anfra template remove names it. Absent when no app was installed"`
	Template    string        `json:"template" doc:"the template, as each app's block names it: owner/repo/path, or local: and the folder's name"`
	Version     string        `json:"version,omitempty"`
	Commit      string        `json:"commit,omitempty"`
	Files       []string      `json:"files" doc:"the files written, in order"`
	Reused      []string      `json:"reused" doc:"the template's modeling and data files the repo has already, the same at the same path, so not written"`
	DataSources []string      `json:"data_sources" doc:"the data sources added to .anfra/data_sources.yml and its example, for the template's data"`
	Ready       bool          `json:"ready" doc:"whether the installed apps have nothing to fix"`
	ToFix       []templateFix `json:"to_fix" doc:"what to fix in the installed apps, each with its file and line: first what keeps an app from opening, then its queries, then the template's names in an app's code"`
	Hints       []string      `json:"hints,omitempty" doc:"what to do next, if anything"`
}

// templateAddFlags are add's flags.
type templateAddFlags struct {
	mapping                          mappingFlags
	apps, listed, into               string
	modeling, data, plan, yes, trust bool
	// listedSet is whether --datasets was passed, even empty.
	listedSet bool
}

func newTemplateAddCmd() *cobra.Command {
	var f templateAddFlags
	cmd := &cobra.Command{
		Use:   "add <template>|<folder>",
		Short: "Add a template to the repo: its apps on your datasets, or with its own modeling and data",
		Example: "  anfra template add <owner>/anfra-templates/ecommerce-overview\n" +
			"  anfra template add <owner>/anfra-templates/ecommerce-overview --modeling --data\n" +
			"  anfra template add <owner>/anfra-templates/ecommerce-overview --plan --json\n" +
			"  anfra template add ./my-templates/sales --untrusted\n" +
			"  anfra template add <owner>/anfra-templates/metric-catalog --datasets all\n" +
			"  anfra template add <owner>/anfra-templates/ecommerce-overview \\\n" +
			"    --dataset ecommerce=sales --model ecommerce_orders=orders \\\n" +
			"    --field revenue=net_revenue --field 'aov=net_revenue / orders_count' \\\n" +
			"    --value ecommerce_orders.status:completed=delivered",
		Long: "Add a template to the repo: its apps on your datasets, or with its own modeling and data.\n\n" +
			"<template> is owner/repo/path, the template's folder in a templates repo on GitHub: its latest\n" +
			"release, <template>@<version> for a released version, or <template>#<commit> for a commit or branch.\n" +
			"<folder> is a template's folder on disk, a path that starts with ./, ../, / or ~.\n\n" +
			"Only releases of the official templates repo install as they are. Anything else, a commit or a\n" +
			"folder included, needs --untrusted. Be careful installing third-party templates: their apps' code runs\n" +
			"with the access of each person who opens them, and can send what it reads out.\n\n" +
			"The apps go into apps/<the template's folder name>/, or the folder --into names, as a path from the\n" +
			"repo's root that starts with apps/, such as apps/sales. A folder that exists is refused. Each app gets\n" +
			"a template block in its <head>, which names the install by a random ID: add prints it, and anfra\n" +
			"template remove takes it.\n\n" +
			"--modeling --data installs the template's models, datasets and data at their paths in the template,\n" +
			"and adds its data source to .anfra/data_sources.yml and its example, so its apps run on its data as\n" +
			"they are. A file your repo has already, with the same bytes at the same path, is reused. A file,\n" +
			"model, dataset or data source of yours with the same name refuses the install. --apps none installs\n" +
			"the modeling and data alone.\n\n" +
			"Installed alone, the apps are mapped onto your datasets: each template dataset onto one of yours, and\n" +
			"each model, field and value the apps use onto one of yours. A field can map onto an AQL expression,\n" +
			"unless a filter or date drill uses it. In a terminal, add asks for each, recommending the names that\n" +
			"match. Every dataset must be mapped. A model, field or value left unmapped keeps the template's name.\n" +
			"--yes takes the recommendations and leaves the rest unmapped. Without a terminal and without --yes,\n" +
			"the flags or --mapping must map every name, and add refuses, listing what they leave out.\n" +
			"--plan --json prints the recommendations and writes nothing: run it first to pick the flags.\n\n" +
			"A template without modeling has apps that use the datasets you give them: --datasets names them, or\n" +
			"all, or add asks, every dataset ticked.\n\n" +
			"After writing, add checks the installed apps, and ends with ready, or the list to fix, each with its\n" +
			"file and line: first what keeps an app from opening, then its queries, then the template's names in\n" +
			"an app's code. Things to fix don't make add fail.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f.listedSet = cmd.Flags().Changed("datasets")
			return runTemplateAdd(cmd, f, args[0])
		},
	}
	fs := cmd.Flags()
	f.mapping.add(cmd)
	fs.StringVar(&f.apps, "apps", "", "the apps to install: all, none, or their file names, comma-separated, such as overview.html,retention.html (default: all). none needs --modeling")
	fs.BoolVar(&f.modeling, "modeling", false, "install the template's models and datasets at their paths in the template. Needs --data")
	fs.BoolVar(&f.data, "data", false, "install the template's data and add its data source, so its apps run on it as they are. Needs --modeling")
	fs.StringVar(&f.listed, "datasets", "", "for a template without modeling, the datasets of yours its apps may use, comma-separated, or all for every dataset the repo has now")
	fs.StringVar(&f.into, "into", "", "the folder to put the apps in, a path that starts with apps/, such as apps/sales (default: apps/<the template's folder name>)")
	fs.BoolVar(&f.plan, "plan", false, "print the parts and the recommended mapping, and write nothing")
	fs.BoolVarP(&f.yes, "yes", "y", false, "take the recommended mapping without asking, and leave the names with none unmapped. Every dataset must still be mapped")
	fs.BoolVar(&f.trust, "untrusted", false, "install a template that isn't a release of the official templates repo: a third party's, a commit, or a folder")
	markPrettyOutput(cmd)
	resultIs[templateAddResult](cmd)
	markInteractable(cmd)
	return cmd
}

func runTemplateAdd(cmd *cobra.Command, f templateAddFlags, arg string) error {
	src, err := parseTemplateSource(arg)
	if err != nil {
		return err
	}
	if err := checkTrusted(src, f.trust, cmd.ErrOrStderr()); err != nil {
		return err
	}
	dir, err := templateRepoDir()
	if err != nil {
		return err
	}
	given, err := f.mapping.given()
	if err != nil {
		return err
	}
	t, err := loadTemplate(cmd.Context(), src)
	if err != nil {
		return err
	}
	_, input := stdinQuestions(cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr())
	terminal := newAuthTerminal(cmd.InOrStdin(), cmd.ErrOrStderr())
	ask := templateQuestions{out: terminal.out, input: input, interactive: terminal.interactive && !f.plan && !f.yes}
	return withTemplateTools(cmd.Context(), func(ctx context.Context, tools *templateTools) error {
		datasets, err := tools.catalog.List(ctx)
		if err != nil {
			return err
		}
		shipped := t.Shipped()
		if src.dir != "" && shipped.Modeling {
			checker := templates.Checker{Mapper: tools.mapper, Queries: tools.cc.Clients.Node}
			var unread *templates.Finding
			if t.Fields, t.Models, unread, err = checker.Describe(ctx, t); err != nil {
				return templateFailed(err)
			}
			if unread != nil {
				printWarning(cmd.ErrOrStderr(), "template_manifest_unread", fmt.Sprintf("The template's fields have no descriptions or synonyms to match yours by, because %s. Run anfra template check on it.", unread.Message))
			}
		}
		stack := shipped.Modeling && shipped.Data && len(datasets) == 0
		parts, err := pickParts(cmd, ask, t, f, templates.Parts{Apps: shipped.Apps, Modeling: stack, Data: stack})
		if err != nil {
			return err
		}
		mapped := len(parts.Apps) > 0 && !parts.Modeling && shipped.Modeling
		if given.Listed, err = listedFor(ask, f, t, parts, datasetNames(datasets), given.Listed); err != nil {
			return err
		}
		var plan templates.Plan
		if mapped || f.plan {
			if plan, err = tools.mapper.Plan(ctx, t, parts, tools.catalog, given); err != nil {
				return templateFailed(err)
			}
		}
		if f.plan {
			return writeResult(cmd, plan)
		}
		mapping := given
		if mapped {
			if mapping, err = settleMapping(ctx, func(m templates.Mapping) (templates.Plan, error) {
				p, err := tools.mapper.Plan(ctx, t, parts, tools.catalog, m)
				return p, templateFailed(err)
			}, plan, given, f, ask); err != nil {
				return err
			}
			if err := checkTargets(ctx, tools.catalog, plan, mapping); err != nil {
				return err
			}
		}
		folder, err := installFolder(dir, f.into, t, len(parts.Apps) > 0)
		if err != nil {
			return err
		}
		in := templates.Install{ID: newInstallID(), Folder: folder, Parts: parts, Mapping: mapping}
		cs, err := tools.mapper.Apply(ctx, t, in)
		if err != nil {
			return templateFailed(err)
		}
		w, err := resolveInstall(ctx, tools, dir, cs)
		if err != nil {
			return err
		}
		if err := w.write(dir); err != nil {
			return err
		}
		res := templateAddResult{
			Template: t.ID, Version: t.Version, Commit: t.Commit,
			Files: sortedKeys(w.created), Reused: sortedKeys(w.reused), DataSources: []string{}, ToFix: []templateFix{},
		}
		for _, ds := range w.dataSources {
			res.DataSources = append(res.DataSources, ds.Name)
		}
		switch {
		case len(parts.Apps) > 0:
			res.Install = in.ID
			if res.ToFix, err = toFix(ctx, tools, cs); err != nil {
				return err
			}
			res.Hints = openHints(cs)
		case strings.HasPrefix(t.ID, "local:"):
			res.Hints = []string{"No app was installed, and the template came from a folder, which anfra template remove can't read again. To take back its modeling and data, delete the files listed under files yourself."}
		default:
			res.Hints = []string{fmt.Sprintf("No app was installed, so the install has no ID. Remove its modeling and data with `anfra template remove %s`.", templateName(t))}
		}
		res.Ready = len(res.ToFix) == 0
		res.Message = addedMessage(t, in, res)
		return writeResult(cmd, res)
	})
}

// addedMessage is add's message: what it installed of t, and where.
func addedMessage(t templates.Template, in templates.Install, res templateAddResult) string {
	var parts []string
	if n := len(in.Parts.Apps); n > 0 {
		parts = append(parts, fmt.Sprintf("%s in %s", count(n, "app"), in.Folder))
	}
	if in.Parts.Modeling {
		parts = append(parts, "its modeling and data")
	}
	msg := fmt.Sprintf("Added %s: %s.", templateName(t), strings.Join(parts, ", and "))
	if res.Install != "" {
		msg = fmt.Sprintf("Added %s as install %s: %s.", templateName(t), res.Install, strings.Join(parts, ", and "))
	}
	if len(res.Reused) > 0 {
		msg += fmt.Sprintf(" Reused %s your repo had already.", count(len(res.Reused), "file"))
	}
	switch {
	case len(in.Parts.Apps) == 0:
	case res.Ready:
		msg += " The apps are ready."
	default:
		msg += fmt.Sprintf(" %s to fix in the apps, listed under to_fix.", count(len(res.ToFix), "thing"))
	}
	return msg
}

func datasetNames(datasets []templates.CatalogDataset) []string {
	names := []string{}
	for _, d := range datasets {
		names = append(names, d.Name)
	}
	return slices.Compact(slices.Sorted(slices.Values(names)))
}

// settleMapping is the mapping to install with: given, then in a terminal the
// user's answers, or with --yes the plan's recommendations. Otherwise every
// name must be given, and add refuses listing those that aren't.
func settleMapping(ctx context.Context, replan func(templates.Mapping) (templates.Plan, error), plan templates.Plan, given templates.Mapping, f templateAddFlags, ask templateQuestions) (templates.Mapping, error) {
	if err := checkGivenUsed(plan, given); err != nil {
		return templates.Mapping{}, err
	}
	var mapping templates.Mapping
	switch {
	case ask.interactive:
		var err error
		if mapping, err = ask.mapping(ctx, replan, plan, given); err != nil {
			return templates.Mapping{}, err
		}
	case f.yes:
		mapping = recommended(plan)
	default:
		if left := notGiven(plan, given); len(left) > 0 {
			return templates.Mapping{}, unmatchedFailure(left)
		}
		mapping = given
	}
	for _, d := range plan.Datasets {
		if _, ok := mapping.Datasets[d.Dataset]; !ok {
			return templates.Mapping{}, refused("--dataset", "required", fmt.Sprintf("No dataset of yours matches the template's dataset %s, so nothing was written. Every template dataset must map onto one of yours: pass --dataset %s=<your dataset>.", d.Dataset, d.Dataset))
		}
	}
	return mapping, nil
}

// checkGivenUsed refuses a --dataset, --model or --field for a name the apps
// planned don't use: Plan ignores it, but one given is a mistake to name.
func checkGivenUsed(plan templates.Plan, given templates.Mapping) error {
	var datasets, models, fields []string
	for _, d := range plan.Datasets {
		datasets = append(datasets, d.Dataset)
	}
	for _, m := range plan.Models {
		models = append(models, m.Model)
	}
	for _, fp := range plan.Fields {
		fields = append(fields, fp.Field)
	}
	for _, c := range []struct {
		flag, what string
		given      map[string]string
		used       []string
	}{{"--dataset", "dataset", given.Datasets, datasets}, {"--model", "model", given.Models, models}, {"--field", "field", given.Fields, fields}} {
		for _, name := range sortedKeys(c.given) {
			if !slices.Contains(c.used, name) {
				return refused(c.flag, "invalid", fmt.Sprintf("The apps use no template %s %s, so %s %s=… maps nothing. Their %ss are %s.", c.what, name, c.flag, name, c.what, strings.Join(c.used, ", ")))
			}
		}
	}
	return nil
}

// recommended is plan's mapping: each name's target, given or recommended,
// and none for a name with neither.
func recommended(plan templates.Plan) templates.Mapping {
	m := templates.Mapping{Datasets: map[string]string{}, Models: map[string]string{}, Fields: map[string]string{}, Values: map[string]map[string]string{}}
	for _, d := range plan.Datasets {
		if d.Target != "" {
			m.Datasets[d.Dataset] = d.Target
		}
	}
	for _, mp := range plan.Models {
		if mp.Target != "" {
			m.Models[mp.Model] = mp.Target
		}
	}
	for _, fp := range plan.Fields {
		if fp.Target != "" {
			m.Fields[fp.Field] = fp.Target
		}
	}
	for _, v := range plan.Values {
		if v.Target != "" {
			setValue(&m, v.Field, v.Value, v.Target)
		}
	}
	return m
}

func setValue(m *templates.Mapping, field, value, target string) {
	if m.Values == nil {
		m.Values = map[string]map[string]string{}
	}
	if m.Values[field] == nil {
		m.Values[field] = map[string]string{}
	}
	m.Values[field][value] = target
}

// unmatchedName is a name of the template's that the mapping given leaves
// out, and the flag that maps it.
type unmatchedName struct {
	templates.Name
	Flag        string `json:"flag"`
	Recommended string `json:"recommended,omitempty"`
}

// notGiven are the names of plan that given doesn't map, with what plan
// recommends for each.
func notGiven(plan templates.Plan, given templates.Mapping) []unmatchedName {
	var left []unmatchedName
	for _, d := range plan.Datasets {
		if _, ok := given.Datasets[d.Dataset]; !ok {
			left = append(left, unmatchedName{templates.Name{Kind: templates.DatasetName, Name: d.Dataset}, "--dataset", d.Target})
		}
	}
	for _, fp := range plan.Fields {
		if _, ok := given.Fields[fp.Field]; !ok {
			left = append(left, unmatchedName{templates.Name{Kind: templates.FieldName, Name: fp.Field}, "--field", fp.Target})
		}
	}
	for _, mp := range plan.Models {
		if _, ok := given.Models[mp.Model]; !ok {
			left = append(left, unmatchedName{templates.Name{Kind: templates.ModelName, Name: mp.Model}, "--model", mp.Target})
		}
	}
	for _, v := range plan.Values {
		if _, ok := given.Values[v.Field][v.Value]; !ok {
			left = append(left, unmatchedName{templates.Name{Kind: templates.ValueName, Name: v.Value, Field: v.Field}, "--value", v.Target})
		}
	}
	return left
}

// unmatchedFailure is add refusing, without a terminal, names nothing maps.
func unmatchedFailure(left []unmatchedName) error {
	var lines []string
	for _, n := range left {
		line := fmt.Sprintf("  %s %s (%s)", n.Kind, n.Name.Name, n.Flag)
		if n.Kind == templates.ValueName {
			line = fmt.Sprintf("  value %q of %s (%s)", n.Name.Name, n.Field, n.Flag)
		}
		if n.Recommended != "" {
			line += ", recommended: " + n.Recommended
		}
		lines = append(lines, line)
	}
	return clierr.Precondition("Nothing maps these names of the template, so nothing was written:\n%s\nMap them with the flags named, pass --yes to take the recommendations and leave the rest unmapped, or run add in a terminal to be asked.", strings.Join(lines, "\n"))
}

// fieldNameRe is a field's name alone, such as revenue or orders.status.
var fieldNameRe = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_]*(\.[\p{L}_][\p{L}\p{N}_]*)?$`)

// checkTargets refuses a target that names what the repo doesn't have: a
// dataset, or a model or field that isn't in each dataset its template name
// maps onto. A field mapped onto an expression is checked after the install,
// by compiling the apps' queries.
func checkTargets(ctx context.Context, catalog *repoCatalog, plan templates.Plan, m templates.Mapping) error {
	targets := map[string]map[string]bool{}
	for _, d := range sortedKeys(m.Datasets) {
		names, err := catalog.Names(ctx, m.Datasets[d])
		if err != nil {
			return err
		}
		if names == nil {
			return refused("--dataset", "invalid", fmt.Sprintf("Your repo has no dataset %s, given for the template's dataset %s, so nothing was written.", m.Datasets[d], d))
		}
		targets[d] = names
	}
	in := func(name string, datasets []string) string {
		for _, d := range datasets {
			if names, ok := targets[d]; ok && !names[name] {
				return m.Datasets[d]
			}
		}
		return ""
	}
	for _, fp := range plan.Fields {
		target, ok := m.Fields[fp.Field]
		if !ok || !fieldNameRe.MatchString(target) {
			continue
		}
		if d := in(target, fp.Datasets); d != "" {
			return refused("--field", "invalid", fmt.Sprintf("Your dataset %s has no field %s, given for the template's field %s, so nothing was written. Run anfra show %s to see its fields.", d, target, fp.Field, d))
		}
	}
	all := slices.Collect(maps.Keys(m.Datasets))
	for _, model := range sortedKeys(m.Models) {
		found := slices.ContainsFunc(all, func(d string) bool { return targets[d][m.Models[model]] })
		if !found {
			return refused("--model", "invalid", fmt.Sprintf("None of the datasets you mapped onto has a model %s, given for the template's model %s, so nothing was written.", m.Models[model], model))
		}
	}
	return nil
}

// resolveInstall sets the modeling and data of cs against the repo at dir: a
// clash refuses the install, naming each, and what the repo has already is
// reused, not written.
func resolveInstall(ctx context.Context, tools *templateTools, dir string, cs templates.Changeset) (installWrite, error) {
	repo, err := templates.ReadRepo(dir)
	if err != nil {
		return installWrite{}, err
	}
	repo.ID = tools.h.repo.ID
	res, err := tools.mapper.Resolve(ctx, cs, repo)
	if err != nil {
		return installWrite{}, templateFailed(err)
	}
	w := installWrite{created: maps.Clone(cs.Files), reused: map[string][]byte{}}
	var clashes []string
	for _, r := range res.Files {
		switch r.Status {
		case templates.Clash:
			clashes = append(clashes, fmt.Sprintf("  %s: %s", r.Name, r.Reason))
		case templates.Reused:
			w.reused[r.Name] = cs.Files[r.Name]
			delete(w.created, r.Name)
		}
	}
	for i, ds := range res.DataSources {
		switch ds.Status {
		case templates.Clash:
			clashes = append(clashes, fmt.Sprintf("  data source %s: %s", ds.Name, ds.Reason))
		case templates.New:
			w.dataSources = append(w.dataSources, cs.DataSources[i])
		}
	}
	if len(clashes) > 0 {
		return installWrite{}, clierr.Precondition("The template's modeling and data clash with your repo's, and add never writes over them, so nothing was written:\n%s\nRename or move yours, or install the apps alone, mapped onto your datasets.", strings.Join(clashes, "\n"))
	}
	return w, nil
}

// pickParts are the parts of t to install: those the flags pick, else, in a
// terminal, those the user ticks in a checklist starting with ticked, else
// ticked.
func pickParts(cmd *cobra.Command, ask templateQuestions, t templates.Template, f templateAddFlags, ticked templates.Parts) (templates.Parts, error) {
	shipped := t.Shipped()
	fs := cmd.Flags()
	if !fs.Changed("apps") && !fs.Changed("modeling") && !fs.Changed("data") {
		if !ask.interactive || len(shipped.Apps) < 2 && !shipped.Modeling {
			return ticked, nil
		}
		return ask.parts(t, ticked)
	}
	parts := templates.Parts{Apps: ticked.Apps, Modeling: f.modeling, Data: f.data}
	switch f.apps {
	case "", "all":
	case "none":
		parts.Apps = nil
	default:
		parts.Apps = nil
		for _, a := range strings.Split(f.apps, ",") {
			if a = strings.TrimSpace(a); a != "" {
				parts.Apps = append(parts.Apps, a)
			}
		}
		if len(parts.Apps) == 0 {
			return templates.Parts{}, refused("--apps", "invalid", "--apps names no app. Pass all, none, or the apps' file names, comma-separated.")
		}
	}
	switch {
	case parts.Data && !parts.Modeling:
		return templates.Parts{}, refused("--data", "invalid", "--data needs --modeling, since the data is what the template's models query. Add --modeling.")
	case len(parts.Apps) == 0 && !parts.Modeling:
		return templates.Parts{}, refused("--apps", "invalid", "--apps none leaves nothing to install. Pick at least one app, or add --modeling --data for the template's modeling and data alone.")
	case parts.Modeling && !parts.Data:
		return templates.Parts{}, refused("--modeling", "invalid", "--modeling needs --data for now: modeling without data, mapped onto your warehouse, comes later. Add --data to run the apps on the template's data.")
	}
	if err := parts.Check(shipped); err != nil {
		return templates.Parts{}, refused("--apps", "invalid", sentence(err))
	}
	return parts, nil
}

// listedFor is the datasets the apps of parts of t list when t ships no
// modeling: those --datasets names, or the user ticks in a terminal, or the
// --mapping file's. A template with modeling lists its own.
func listedFor(ask templateQuestions, f templateAddFlags, t templates.Template, parts templates.Parts, repo, given []string) ([]string, error) {
	switch {
	case t.Shipped().Modeling && f.listedSet:
		return nil, refused("--datasets", "invalid", "--datasets is for a template without modeling. This template's apps list its own datasets, and --dataset maps each onto one of yours.")
	case t.Shipped().Modeling || len(parts.Apps) == 0:
		return given, nil
	case f.listedSet:
		if strings.TrimSpace(f.listed) == "all" {
			return repo, nil
		}
		var picked []string
		for _, d := range strings.Split(f.listed, ",") {
			if d = strings.TrimSpace(d); d != "" {
				picked = append(picked, d)
			}
		}
		given = picked
		if len(given) == 0 {
			return nil, refused("--datasets", "invalid", "--datasets names no dataset. Pass all, or your datasets' names, comma-separated.")
		}
	case ask.interactive && len(repo) > 0:
		ticked := given
		if ticked == nil {
			ticked = repo
		}
		return ask.datasets("Datasets the apps of "+templateName(t)+" may use", repo, ticked)
	case given == nil && !f.plan:
		return nil, refused("--datasets", "required", "The template ships no modeling, so its apps use the datasets you give them, and add can't ask which here. Pass --datasets all, or your datasets' names, comma-separated.")
	}
	for _, d := range given {
		if !slices.Contains(repo, d) {
			return nil, refused("--datasets", "invalid", fmt.Sprintf("Your repo has no dataset %s. Its datasets are %s.", d, strings.Join(repo, ", ")))
		}
	}
	return slices.Compact(slices.Sorted(slices.Values(given))), nil
}
