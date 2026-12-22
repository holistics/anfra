package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/envflag"
	"github.com/holistics/anfra/internal/home"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/internal/publish"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/templates"
)

// newTemplateCmd groups the commands that install app templates into the
// repo (docs/designs/templates.md). They are CLI commands only, never ops: a
// server mustn't fetch from the internet and write repo files for its callers.
func newTemplateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "template",
		Short: "Add app templates to the repo, map them onto your datasets, and remove them, or write and release templates",
		Long: "Add app templates to the repo, map them onto your datasets, and remove them.\n\n" +
			"A template is a set of Data Apps, shipped with the modeling and data they run on. `anfra template add`\n" +
			"installs its apps with its modeling and data, to run on the template's own data, or its apps alone,\n" +
			"mapped onto your datasets: the datasets, fields and values the apps' AQL uses are rewritten to yours,\n" +
			"once, at install. `.anfra/templates.yml` records each install: where it came from, how it was mapped,\n" +
			"and the files it wrote. `anfra template map` maps an install again, keeping your edits, and\n" +
			"`anfra template remove` removes it.\n\n" +
			"To write templates of your own: `anfra template init` sets up a templates repo, `anfra template new` adds\n" +
			"a template to it, `anfra template check` checks one, and `anfra template release` releases one.",
		Args: cobra.NoArgs,
	}
	cmd.AddCommand(newTemplateAddCmd(), newTemplateMapCmd(), newTemplateRemoveCmd(), newTemplateCheckCmd(), newTemplateIndexCmd(), newTemplateInitCmd(), newTemplateNewCmd(), newTemplateReleaseCmd())
	return cmd
}

// templateFlags are add's and map's: the apps to install, and the mapping.
type templateFlags struct {
	apps           string
	datasets       []string
	listed         string
	fields         []string
	values         []string
	mappingFile    string
	plan, yes      bool
	modeling, data bool
}

func (f *templateFlags) add(cmd *cobra.Command) {
	fs := cmd.Flags()
	fs.StringVar(&f.apps, "apps", "", "the apps to install: all, none, or their file names, comma-separated, such as overview.html,retention.html (default: all). none needs --modeling")
	fs.BoolVar(&f.modeling, "modeling", false, "install the template's models and datasets, at their paths in the template. Needs --data until phase 2")
	fs.BoolVar(&f.data, "data", false, "install the template's data and add its data source, so the apps run on it unmapped. Needs --modeling")
	fs.StringArrayVar(&f.datasets, "dataset", nil, "map a template dataset onto one of yours, as <template dataset>=<your dataset>. Once per template dataset the apps use; several may map onto the same one")
	fs.StringVar(&f.listed, "datasets", "", "for a template without modeling: the datasets of yours its apps may use, comma-separated, or all for every dataset the repo has now. In a terminal, add asks, with every dataset ticked")
	fs.StringArrayVar(&f.fields, "field", nil, "map a template field onto AQL of yours, as <field>=<target>: the field as model.field or a bare dataset-level name, the target a field or an expression, such as 'aov=net_revenue / orders_count'. Once per field, for the whole install")
	fs.StringArrayVar(&f.values, "value", nil, "map a value the apps' AQL compares a field with onto one of yours, as <field>:<value>=<your value>, such as ecommerce_orders.status:completed=delivered")
	fs.StringVar(&f.mappingFile, "mapping", "", "read the mapping from a file: JSON or YAML with datasets, fields and values, or listed for a template without modeling, as .anfra/templates.yml records one. Flags override it")
	fs.BoolVar(&f.plan, "plan", false, "print the recommended mapping, and the parts with their files, and change nothing. Its result is the plan; with --json, the agent's way in")
	fs.BoolVarP(&f.yes, "yes", "y", false, fmt.Sprintf("take every recommended match that scores %d or more, without asking, and fail listing what's left", templates.ConfidentScore))
}

// given is the mapping the flags give: the --mapping file's, with each
// --dataset, --field and --value over it.
func (f templateFlags) given() (templates.Mapping, error) {
	m := templates.Mapping{Datasets: map[string]string{}, Fields: map[string]string{}, Values: map[string]map[string]string{}}
	if f.mappingFile != "" {
		content, err := os.ReadFile(f.mappingFile)
		if err != nil {
			return templates.Mapping{}, refused("--mapping", "invalid", fmt.Sprintf("--mapping: %v.", err))
		}
		var file templates.Mapping
		dec := yaml.NewDecoder(bytes.NewReader(content))
		dec.KnownFields(true)
		if err := dec.Decode(&file); err != nil {
			return templates.Mapping{}, refused("--mapping", "invalid", fmt.Sprintf("%s isn't a mapping: an object of datasets, fields and values. %v.", f.mappingFile, err))
		}
		m = merged(m, file)
	}
	for _, d := range f.datasets {
		t, u, ok := strings.Cut(d, "=")
		if !ok || strings.TrimSpace(t) == "" || strings.TrimSpace(u) == "" {
			return templates.Mapping{}, refused("--dataset", "invalid", fmt.Sprintf("--dataset %q: write <template dataset>=<your dataset>, such as ecommerce=sales.", d))
		}
		m.Datasets[strings.TrimSpace(t)] = strings.TrimSpace(u)
	}
	for _, fl := range f.fields {
		k, target, ok := strings.Cut(fl, "=")
		if !ok || strings.TrimSpace(k) == "" || strings.TrimSpace(target) == "" {
			return templates.Mapping{}, refused("--field", "invalid", fmt.Sprintf("--field %q: write <field>=<target>, such as revenue=net_revenue.", fl))
		}
		m.Fields[strings.TrimSpace(k)] = strings.TrimSpace(target)
	}
	for _, v := range f.values {
		k, rest, ok := strings.Cut(v, ":")
		literal, value, ok2 := strings.Cut(rest, "=")
		if !ok || !ok2 || strings.TrimSpace(k) == "" {
			return templates.Mapping{}, refused("--value", "invalid", fmt.Sprintf("--value %q: write <field>:<value>=<your value>, such as ecommerce_orders.status:completed=delivered.", v))
		}
		k = strings.TrimSpace(k)
		if m.Values[k] == nil {
			m.Values[k] = map[string]string{}
		}
		m.Values[k][literal] = value
	}
	return m, nil
}

// merged is base with over's entries over its own.
func merged(base, over templates.Mapping) templates.Mapping {
	m := templates.Mapping{Datasets: map[string]string{}, Fields: map[string]string{}, Values: map[string]map[string]string{}}
	for _, src := range []templates.Mapping{base, over} {
		maps.Copy(m.Datasets, src.Datasets)
		maps.Copy(m.Fields, src.Fields)
		for k, values := range src.Values {
			if m.Values[k] == nil {
				m.Values[k] = map[string]string{}
			}
			maps.Copy(m.Values[k], values)
		}
		if src.Listed != nil {
			m.Listed = slices.Clone(src.Listed)
		}
	}
	return m
}

// appsPicked are the apps --apps picks of those shipped: all of them, unless
// asked otherwise.
func appsPicked(flag string, shipped []string) ([]string, error) {
	switch flag {
	case "", "all":
		return shipped, nil
	case "none":
		return nil, nil
	}
	var apps []string
	for _, a := range strings.Split(flag, ",") {
		if a = strings.TrimSpace(a); a != "" {
			apps = append(apps, a)
		}
	}
	for _, a := range apps {
		if !slices.Contains(shipped, a) {
			return nil, refused("--apps", "invalid", fmt.Sprintf("The template has no app %s. Its apps are %s.", a, strings.Join(shipped, ", ")))
		}
	}
	if len(apps) == 0 {
		return nil, refused("--apps", "invalid", "--apps names no app. Pass all, or the apps' file names, comma-separated.")
	}
	return apps, nil
}

// templateRepoDir is the repo in the current directory, which a template is
// installed into.
func templateRepoDir() (string, error) {
	dir, ok := anfraRepoDir()
	if !ok {
		return "", clierr.Precondition("This isn't an anfra repo. Run anfra template in a repo's folder, or set one up with `anfra init`.")
	}
	return dir, nil
}

// templateGitHubURL stands in for GitHub's hosts, raw files, archives and
// release assets alike: GitHub's own when empty. Tests serve their own.
var templateGitHubURL string

// templateFetcher fetches templates through their repos' indexes, which it
// caches in anfra's folder.
func templateFetcher() templates.Fetcher {
	return &templates.IndexFetcher{
		RawURL:     templateGitHubURL,
		GitHubURL:  templateGitHubURL,
		ReleaseURL: templateGitHubURL,
		CacheDir:   home.Dir(),
		Off:        envflag.On(envflag.NoTemplatesIndex),
		Client:     &http.Client{Timeout: 5 * time.Minute},
	}
}

// fetchTemplate fetches ref, refused when it needs a newer anfra.
func fetchTemplate(ctx context.Context, ref templates.Ref) (templates.Template, error) {
	t, err := templateFetcher().Fetch(ctx, ref)
	if err != nil {
		return templates.Template{}, templateFailed(err)
	}
	if err := t.CheckAnfraVersion(meta.Version); err != nil {
		return templates.Template{}, templateFailed(err)
	}
	return t, nil
}

// isTemplatePath reports whether arg names a template's folder on disk, not
// owner/repo[/path].
func isTemplatePath(arg string) bool {
	return strings.HasPrefix(arg, ".") || strings.HasPrefix(arg, "/") || strings.HasPrefix(arg, "~")
}

// readLocalTemplate reads the template in the folder at arg as it is on
// disk, with the fields its apps use worked out as index works them out for
// a release, refused when it needs a newer anfra. Its ID is the folder's
// absolute path.
func readLocalTemplate(ctx context.Context, arg string) (templates.Template, error) {
	if rest, ok := strings.CutPrefix(arg, "~"); ok {
		if rest != "" && rest[0] != '/' && rest[0] != filepath.Separator {
			return templates.Template{}, clierr.Precondition("%s names another user's home folder, and add reads only ~ as yours. Write the folder's full path instead.", arg)
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return templates.Template{}, err
		}
		arg = home + rest
	}
	dir, err := filepath.Abs(arg)
	if err != nil {
		return templates.Template{}, err
	}
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
		return templates.Template{}, clierr.Precondition("%s has no manifest.json, so it isn't a template's folder.", dir)
	}
	t, err := templates.ReadTemplate(os.DirFS(dir), ".")
	if err != nil {
		return templates.Template{}, templateFailed(err)
	}
	if err := t.CheckDataSource(); err != nil {
		return templates.Template{}, templateFailed(err)
	}
	t.ID = dir
	entry, err := templateEntry(ctx, dir, t)
	if err != nil {
		return templates.Template{}, templateFailed(fmt.Errorf("read the template in %s: %w", dir, err))
	}
	t.Fields = entry.Fields
	if err := t.CheckAnfraVersion(meta.Version); err != nil {
		return templates.Template{}, templateFailed(err)
	}
	return t, nil
}

// templateEntry is what the index says of t, the template in dir: its apps
// read by anfra-node, against its own stack when it ships modeling.
func templateEntry(ctx context.Context, dir string, t templates.Template) (templates.IndexEntry, error) {
	var entry templates.IndexEntry
	err := withTemplateChecker(ctx, dir, t, func(ctx context.Context, c templates.Checker) error {
		var err error
		entry, err = c.Entry(ctx, t)
		return err
	})
	return entry, err
}

// templateFailed is err as the CLI tells it: one the templates package
// formed, which says what the install can't do as things are, as such.
func templateFailed(err error) error {
	if _, ok := err.(*apperr.Error); ok || err == nil {
		return err
	}
	return clierr.Precondition("%s", sentence(err))
}

// sentence is err's message as a sentence: capitalized, with a full stop.
func sentence(err error) string {
	msg := err.Error()
	r, n := utf8.DecodeRuneInString(msg)
	return string(unicode.ToUpper(r)) + msg[n:] + "."
}

// withMapperFor runs fn with the repo's mapper and catalog when an install
// maps apps, and with neither when it doesn't.
func withMapperFor(ctx context.Context, maps bool, fn func(context.Context, templates.Mapper, templates.Catalog) error) error {
	if maps {
		return withTemplateMapper(ctx, fn)
	}
	return fn(ctx, templates.Mapper{}, nil)
}

// mappingAsked is what an install's mapping is settled from: the parts of t
// installed, the mapping given by the flags, and prior, the recorded one for
// map. input is the command's one reader of answers, shared with pickParts.
type mappingAsked struct {
	t            templates.Template
	parts        templates.Parts
	prior, given templates.Mapping
	f            templateFlags
	input        publish.Input
}

// installMapping is the mapping to install a.parts of a.t with: given, over
// prior where given says nothing. Asked for what's left in a terminal, or
// with --yes the plan's confident matches. With --plan, it is the plan and
// nothing else. With no catalog, the install maps nothing.
func installMapping(ctx context.Context, cmd *cobra.Command, m templates.Mapper, catalog templates.Catalog, a mappingAsked) (templates.Mapping, *templates.Plan, error) {
	t, parts, prior, given, f := a.t, a.parts, a.prior, a.given, a.f
	start := merged(prior, given)
	terminal := newAuthTerminal(cmd.InOrStdin(), cmd.ErrOrStderr())
	if !f.plan && (catalog == nil || !f.yes && !terminal.interactive) {
		return start, nil, nil
	}
	p, err := m.Plan(ctx, t, parts, catalog, start)
	if err != nil {
		return templates.Mapping{}, nil, templateFailed(err)
	}
	if err := checkPicked(t, parts, p, given); err != nil {
		return templates.Mapping{}, nil, err
	}
	switch {
	case f.plan:
		return templates.Mapping{}, &p, nil
	case f.yes:
		mapping, left := p.Complete(start)
		if !left.Empty() {
			return templates.Mapping{}, nil, unsettledFailure(left)
		}
		return mapping, nil, nil
	}
	q := mappingQuestions{out: terminal.out, input: a.input}
	picked, replan, err := q.datasets(p, prior, given)
	if err != nil {
		return templates.Mapping{}, nil, err
	}
	if replan {
		if p, err = m.Plan(ctx, t, parts, catalog, templates.Mapping{Datasets: picked, Fields: start.Fields}); err != nil {
			return templates.Mapping{}, nil, templateFailed(err)
		}
	}
	mapping, err := q.targets(p, prior, given)
	if err != nil {
		return templates.Mapping{}, nil, err
	}
	mapping.Datasets = picked
	if valuesStale(p, mapping) {
		if p, err = m.Plan(ctx, t, parts, catalog, mapping); err != nil {
			return templates.Mapping{}, nil, templateFailed(err)
		}
	}
	return q.values(p, prior, given, mapping), nil, nil
}

// checkPicked refuses a --dataset for a template dataset the apps planned in
// p don't use. Plan ignores such a pick, as map's recorded picks for the
// apps it drops are, but one given is a mistake to name.
func checkPicked(t templates.Template, parts templates.Parts, p templates.Plan, given templates.Mapping) error {
	if !mappedAlone(t, parts) {
		return nil
	}
	var used []string
	for _, d := range p.Datasets {
		used = append(used, d.Dataset)
	}
	for _, d := range slices.Sorted(maps.Keys(given.Datasets)) {
		if !slices.Contains(used, d) {
			return refused("--dataset", "invalid", fmt.Sprintf("The chosen apps use no template dataset %s. They use %s.", d, strings.Join(used, ", ")))
		}
	}
	return nil
}

// unsettledFailure is --yes failing on what it couldn't settle.
func unsettledFailure(left templates.Unsettled) error {
	var lines []string
	if len(left.Datasets) > 0 {
		lines = append(lines, "  template datasets with no dataset of yours: "+strings.Join(left.Datasets, ", ")+" (--dataset)")
	}
	if len(left.Fields) > 0 {
		lines = append(lines, fmt.Sprintf("  fields with no match scoring %d or more: %s (--field)", templates.ConfidentScore, strings.Join(left.Fields, ", ")))
	}
	if len(left.Values) > 0 {
		lines = append(lines, "  values with no match: "+strings.Join(left.Values, ", ")+" (--value)")
	}
	return commandFailedWith("--yes left these for you to map. Map them with the flags named, or run without --yes to be asked:\n"+strings.Join(lines, "\n"), left)
}

// mappedAlone reports whether installing parts of t maps its apps: apps
// alone, from a template that ships the modeling they query.
func mappedAlone(t templates.Template, parts templates.Parts) bool {
	return len(parts.Apps) > 0 && !parts.Modeling && t.Shipped().Modeling
}

// templateInstallResult is add's result.
type templateInstallResult struct {
	Message  string `json:"message"`
	Install  string `json:"install" doc:"the install's name in .anfra/templates.yml, by which map and remove name it"`
	Template string `json:"template"`
	Version  string `json:"version,omitempty"`
	Commit   string `json:"commit,omitempty"`
	// Files are the files written, and Reused those the repo had already,
	// each in order of path.
	Files  []string `json:"files"`
	Reused []string `json:"reused" doc:"the template's modeling and data files your repo has already, the same at the same path: not written, and listed under this install too"`
	// DataSources are the data sources added, in order of name.
	DataSources       []string                 `json:"data_sources" doc:"the data sources added to .anfra/data_sources.yml and its example, for the template's data"`
	CheckAfterInstall []templates.ControlValue `json:"check_after_install" doc:"the values the apps' filter controls set on fields, such as a filter's default. No mapping rewrites them: check that each is one of your data's values."`
}

func newTemplateAddCmd() *cobra.Command {
	var f templateFlags
	var into string
	cmd := &cobra.Command{
		Use:   "add <template>",
		Short: "Add a template to the repo: its apps mapped onto your datasets, or with its own modeling and data",
		Example: "  anfra template add <owner>/anfra-templates/ecommerce-overview\n" +
			"  anfra template add <owner>/anfra-templates/ecommerce-overview --modeling --data\n" +
			"  anfra template add <owner>/anfra-templates/ecommerce-overview --plan --json\n" +
			"  anfra template add ../anfra-templates/ecommerce-overview --modeling --data\n" +
			"  anfra template add <owner>/anfra-templates/metric-catalog --datasets all\n" +
			"  anfra template add <owner>/anfra-templates/ecommerce-overview \\\n" +
			"    --dataset ecommerce=sales \\\n" +
			"    --field revenue=net_revenue \\\n" +
			"    --field ecommerce_orders.created_at=orders.placed_at \\\n" +
			"    --field 'aov=net_revenue / orders_count' \\\n" +
			"    --value ecommerce_orders.status:completed=delivered",
		Long: "Add a template to the repo: its apps mapped onto your datasets, or with its own modeling and data.\n\n" +
			"The template is <owner>/<repo>[/<path>]: its latest release, or <template>@<version> for a released\n" +
			"version, or <template>#<commit> for a commit or branch of its repo. Its apps go into\n" +
			"apps/<folder>/, the template's own folder name, such as apps/ecommerce-overview/, or the folder\n" +
			"--into names. A folder that exists already is refused.\n\n" +
			"Each install has a name in .anfra/templates.yml: the template's folder name, then -2, -3 for further\n" +
			"installs of it. Each app gets <meta name=\"anfra-template\" content=\"<install>/apps/<file>\"> in its\n" +
			"<head>, so the record finds it however you rename, move or edit it. Models and datasets are found by\n" +
			"their names, and the data by its data source. add, map and remove keep the record's paths current,\n" +
			"so you never edit it by hand, and anfra validate reports files that moved. Delete an app to drop it\n" +
			"from the install.\n\n" +
			"The repo is public on GitHub, with the index.json `anfra template index` writes committed at its root:\n" +
			"add reads its releases, their checksums and the fields its apps use from there, at the repo's default\n" +
			"branch, or at the <commit>. Each index is cached in anfra's folder for a day.\n\n" +
			"A template you are writing is added from its folder on disk: a path that starts with ., / or ~ (your\n" +
			"home folder, never another user's ~user). add reads the folder as it is, and works out the fields its\n" +
			"apps use as `anfra template index` does for a release, running its apps against its own data. Its apps\n" +
			"go into apps/<folder>/. This is a development install: it records the folder's absolute path as its\n" +
			"template, with no version or commit, and only this machine has that path.\n\n" +
			"Parts: the apps, the modeling (models/ and datasets/) and the data (a DuckDB file under example-data/).\n" +
			"--modeling --data installs the template's modeling and data at their paths in the template, and adds\n" +
			"its data source to .anfra/data_sources.yml and its example, so the apps run on the template's data as\n" +
			"they are. A file your repo has already, the same at the same path, is reused, and listed under this\n" +
			"install too. A model, dataset or data source of the same name with other content refuses the install,\n" +
			"naming each. --data needs --modeling, and --apps none installs the modeling and data alone. Modeling\n" +
			"without data, mapped onto your warehouse, comes in phase 2.\n\n" +
			"Mapping, for the apps installed alone: the apps query the template's datasets. Each template dataset\n" +
			"they use maps onto a dataset of yours, several onto the same one if need be. Each field they use maps\n" +
			"onto a field of yours or an AQL expression, once for the whole install, and each value their AQL\n" +
			"compares a field with onto one of your data's values. The apps' AQL is rewritten with the mapping once,\n" +
			"at install, and every target is checked in your datasets. Each app's <meta name=\"anfra-datasets\">,\n" +
			"the datasets it may use, then lists the datasets of yours it was mapped onto.\n\n" +
			"A template without modeling has apps that build their queries from whatever datasets they are given.\n" +
			"In a terminal, add asks which of your datasets they may use, with every one ticked, or those a\n" +
			"--mapping file's listed names. Without a terminal, --datasets names them, or that listed does, or\n" +
			"--datasets all takes every dataset the repo has now, written out: a dataset added later isn't listed\n" +
			"until `anfra template map <install> --datasets all`.\n\n" +
			"In a terminal, add asks: first which parts to install (modeling and data start ticked when your repo\n" +
			"has no datasets), then, for the apps alone, a dataset of yours for each template dataset, ranked by\n" +
			"how many of its fields it covers, then a target for each field (the best match first, fields with no\n" +
			"match before the rest), then each value. Without a terminal, the flags or --mapping give the\n" +
			"mapping, and add fails naming what they leave out. --yes takes the recommended matches that score\n" +
			fmt.Sprintf("%d or more out of 100, and fails listing what's left. --plan prints the recommendations and changes\n", templates.ConfidentScore) +
			"nothing: run it first, with --json, to pick the flags.\n\n" +
			"After the install, check the values the apps' filter controls set (check_after_install): no mapping\n" +
			"rewrites them.\n\n" +
			"Its result is the install: its name, the template, the files written and reused, and the data\n" +
			"sources added. With --plan, it is the plan: the parts with their files, each app with the datasets it\n" +
			"will list, the dataset ranking per template dataset, each field's candidates with their scores and\n" +
			"reasons and its values' matches, the fields with no match, and the values to check after install.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			local := isTemplatePath(args[0])
			var ref templates.Ref
			if !local {
				var err error
				if ref, err = templates.ParseRef(args[0]); err != nil {
					return refused("template", "invalid", sentence(err))
				}
			}
			dir, err := templateRepoDir()
			if err != nil {
				return err
			}
			given, err := f.given()
			if err != nil {
				return err
			}
			var t templates.Template
			if local {
				t, err = readLocalTemplate(cmd.Context(), args[0])
			} else {
				t, err = fetchTemplate(cmd.Context(), ref)
			}
			if err != nil {
				return err
			}
			if local && !f.plan {
				printWarning(cmd.ErrOrStderr(), "template_local_install", fmt.Sprintf("This is a development install. .anfra/templates.yml records it by the folder's absolute path, %s, which only this machine has, so teammates who pull the repo can't `anfra template map` it. Install a release for them.", t.ID))
			}
			_, input := stdinQuestions(cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr())
			repoNow, err := templateRepoOf(dir, templates.Changeset{})
			if err != nil {
				return err
			}
			shipped := t.Shipped()
			stack := shipped.Modeling && len(repoNow.Datasets()) == 0
			parts, err := pickParts(cmd, input, t, f, "Add "+templateName(t), templates.Parts{Apps: shipped.Apps, Modeling: stack, Data: stack && shipped.Data})
			if err != nil {
				return err
			}
			if given.Listed, err = listedFor(cmd, input, f, t, parts, datasetsAsked{
				title: "Datasets the apps of " + templateName(t) + " may use", repo: repoNow.Datasets(), ticked: repoNow.Datasets(), given: given.Listed, required: !f.plan,
			}); err != nil {
				return err
			}
			loc, err := locateInstalls(cmd, dir)
			if err != nil {
				return err
			}
			rec := loc.Record
			target := templates.Target{Name: rec.NewInstallName(t, repoNow)}
			if !f.plan {
				if target.Folder, err = installFolder(dir, into, t); err != nil {
					return err
				}
			}
			var cs templates.Changeset
			var plan *templates.Plan
			err = withMapperFor(cmd.Context(), mappedAlone(t, parts), func(ctx context.Context, m templates.Mapper, catalog templates.Catalog) error {
				mapping, p, err := installMapping(ctx, cmd, m, catalog, mappingAsked{t: t, parts: parts, given: given, f: f, input: input})
				if err != nil || p != nil {
					plan = p
					return err
				}
				cs, err = m.Apply(ctx, t, parts, mapping, target)
				return templateFailed(err)
			})
			if err != nil {
				return err
			}
			if plan != nil {
				return writeResult(cmd, plan)
			}
			written, err := resolveStack(dir, cs)
			if err != nil {
				return err
			}
			if err := written.write(dir); err != nil {
				return err
			}
			rec.Installs[cs.Target.Name] = cs.Install
			if err := templates.Write(dir, rec); err != nil {
				return err
			}
			return writeResult(cmd, templateInstallResult{
				Message:           addedMessage(t, cs, written),
				Install:           cs.Target.Name,
				Template:          t.ID,
				Version:           t.Version,
				Commit:            t.Commit,
				Files:             slices.Sorted(maps.Keys(written.files)),
				Reused:            written.reused,
				DataSources:       dataSourceNames(written.dataSources),
				CheckAfterInstall: t.Controls(cs.Install.Parts.Apps),
			})
		},
	}
	f.add(cmd)
	cmd.Flags().StringVar(&into, "into", "", "the folder to put the apps in, under apps/ (default: apps/<the template's folder>)")
	markPrettyOutput(cmd)
	resultIs[templateInstallResult](cmd)
	markInteractable(cmd)
	return cmd
}

// templateName is t's ID with its version, or its commit, or the folder it
// was read from.
func templateName(t templates.Template) string {
	switch {
	case t.Version != "":
		return t.ID + "@" + t.Version
	case t.Commit != "":
		return t.ID + "#" + t.Commit
	}
	return t.ID
}

// count is n of noun, a noun that takes an s for more than one.
func count(n int, noun string) string {
	return fmt.Sprintf("%d %s", n, plural(n, noun, noun+"s"))
}

// installFolder is where the apps of t go, relative to the repo: into, or
// apps/ and the template's folder. It must be under apps/, and not on disk
// yet.
func installFolder(dir, into string, t templates.Template) (string, error) {
	folder := "apps/" + path.Base(filepath.ToSlash(t.ID))
	if into != "" {
		folder = path.Clean(filepath.ToSlash(into))
		if !strings.HasPrefix(folder, "apps/") || !filepath.IsLocal(filepath.FromSlash(folder)) {
			return "", refused("--into", "invalid", fmt.Sprintf("--into %s: pick a folder under apps/, where anfra serve and publish find Data Apps.", into))
		}
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(folder))); err == nil {
		return "", clierr.Precondition("%s exists already, and add never writes over it. Pick another folder with --into, such as --into %s-2.", folder, folder)
	}
	return folder, nil
}

// writeChangeset writes files into the repo at dir, and deletes the paths of
// deleted.
func writeChangeset(dir string, files map[string][]byte, deleted []string) error {
	for _, p := range slices.Sorted(maps.Keys(files)) {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(full, files[p], 0o644); err != nil { //nolint:gosec // G306: repo files, committed and published
			return err
		}
	}
	for _, p := range deleted {
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(p))); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		removeEmptyParents(dir, path.Dir(p))
	}
	return nil
}

// removeEmptyParents removes folder and the folders above it while they
// are empty, keeping the repo's layout: apps/, models/ and datasets/.
func removeEmptyParents(dir, folder string) {
	for folder != "." && !slices.Contains(initLayout, folder) {
		if os.Remove(filepath.Join(dir, filepath.FromSlash(folder))) != nil {
			return
		}
		folder = path.Dir(folder)
	}
}

// addedMessage is add's message: what it installed of t, and where.
func addedMessage(t templates.Template, cs templates.Changeset, w stackWritten) string {
	var parts []string
	if n := len(cs.Install.Parts.Apps); n > 0 {
		parts = append(parts, fmt.Sprintf("%s in %s", count(n, "app"), cs.Target.Folder))
	}
	if cs.Install.Parts.Modeling {
		parts = append(parts, "its modeling and data")
	}
	msg := fmt.Sprintf("Added %s as %s: %s.", templateName(t), cs.Target.Name, strings.Join(parts, ", and "))
	if len(w.reused) > 0 {
		msg += fmt.Sprintf(" Reused %s your repo had already.", count(len(w.reused), "file"))
	}
	if len(w.dataSources) > 0 {
		msg += fmt.Sprintf(" Added the data source %s.", strings.Join(dataSourceNames(w.dataSources), ", "))
	}
	return msg
}

func dataSourceNames(sources []templates.DataSource) []string {
	names := []string{}
	for _, ds := range sources {
		names = append(names, ds.Name)
	}
	return names
}
