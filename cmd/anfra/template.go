package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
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
	"github.com/holistics/anfra/internal/home"
	"github.com/holistics/anfra/internal/meta"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/templates"
)

// newTemplateCmd groups the commands that install app templates into the repo
// and remove them, and those that write, check and release templates
// (docs/designs/templates.md). They are CLI commands only,
// never ops: a server mustn't fetch from the internet and write repo files for
// its callers.
func newTemplateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "template",
		Short: "Add app templates to the repo, remove them, and write and release templates",
		Long: "Add app templates to the repo, remove them, and write and release templates.\n\n" +
			"A template is a set of Data Apps, shipped with the modeling and data they run on. `anfra template add`\n" +
			"installs its apps on your datasets, with their names rewritten to yours, or with the template's own\n" +
			"modeling and data. `anfra template remove` removes an install.\n\n" +
			"Templates live in a templates repo on GitHub, each in a folder of its own. `anfra template init` sets\n" +
			"one up, `anfra template new` adds a template, `anfra template check` checks it, and\n" +
			"`anfra template release` releases it. `anfra template index` builds the repo's index.json from its\n" +
			"release tags.",
		Args: cobra.NoArgs,
	}
	cmd.AddCommand(newTemplateAddCmd(), newTemplateRemoveCmd(), newTemplateInitCmd(), newTemplateNewCmd(), newTemplateCheckCmd(), newTemplateIndexCmd(), newTemplateReleaseCmd())
	return cmd
}

// templateSource is where a template is read from: a release or commit on
// GitHub, or a folder on disk.
type templateSource struct {
	ref templates.Ref
	// dir is the folder, absolute, for a template on disk.
	dir string
}

// parseTemplateSource reads add's argument: a folder when it starts with ., /
// or ~ (only ~ as yours), else a template reference.
func parseTemplateSource(arg string) (templateSource, error) {
	if !strings.HasPrefix(arg, ".") && !strings.HasPrefix(arg, "~") && !filepath.IsAbs(arg) {
		ref, err := templates.ParseRef(arg)
		if err != nil {
			return templateSource{}, refused("template", "invalid", sentence(err))
		}
		return templateSource{ref: ref}, nil
	}
	if rest, ok := strings.CutPrefix(arg, "~"); ok {
		if rest != "" && rest[0] != '/' && rest[0] != filepath.Separator {
			return templateSource{}, refused("template", "invalid", arg+" names another user's home folder, and add reads only ~ as yours. Write the folder's full path instead.")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return templateSource{}, err
		}
		arg = home + rest
	}
	dir, err := filepath.Abs(arg)
	if err != nil {
		return templateSource{}, err
	}
	return templateSource{dir: dir}, nil
}

// String is the template as the user names it.
func (s templateSource) String() string {
	switch {
	case s.dir != "":
		return s.dir
	case s.ref.Version != "":
		return s.ref.ID + "@" + s.ref.Version
	case s.ref.Commit != "":
		return s.ref.ID + "#" + s.ref.Commit
	}
	return s.ref.ID
}

// checkTrusted refuses a template that isn't a release of the official
// templates repo unless the user passed --untrusted, and warns when they did.
// A template's apps run with the access of each reader, and can send what they
// read out.
func checkTrusted(s templateSource, untrusted bool, stderr io.Writer) error {
	if s.dir == "" && s.ref.Official() {
		return nil
	}
	if !untrusted {
		return refused("--untrusted", "required", fmt.Sprintf("%s isn't a release of the official templates repo, %s, so add installs it only with --untrusted. "+
			"Be careful installing third-party templates: their apps' code runs with the access of each person who opens them, and can send what it reads out. Read the template's apps before you pass --untrusted.", s, templates.OfficialRepo))
	}
	printWarning(stderr, "template_untrusted", fmt.Sprintf("Be careful installing third-party templates. %s isn't a release of the official templates repo, and its apps' code runs with the access of each person who opens them, and can send what it reads out. Read its apps before you publish them.", s))
	return nil
}

// newTemplateFetcher fetches templates through their repos' indexes, which it
// caches in anfra's folder. Tests serve their own GitHub.
var newTemplateFetcher = func() templates.Fetcher {
	return &templates.IndexFetcher{CacheDir: home.Dir(), Client: &http.Client{Timeout: 10 * time.Minute}}
}

// loadTemplate fetches the template s names, or reads its folder, refused
// when it needs a newer anfra.
func loadTemplate(ctx context.Context, s templateSource) (templates.Template, error) {
	var t templates.Template
	var err error
	if s.dir != "" {
		t, err = templates.ReadLocalTemplate(s.dir)
	} else {
		t, err = newTemplateFetcher().Fetch(ctx, s.ref)
	}
	if err != nil {
		return templates.Template{}, templateFailed(err)
	}
	return t, templateFailed(t.CheckAnfraVersion(meta.Version))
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

// templateFailed is err as the CLI tells it: one the templates package formed
// says what the install can't do as things are.
func templateFailed(err error) error {
	if _, ok := err.(*apperr.Error); ok || err == nil {
		return err
	}
	return clierr.Precondition("%s", sentence(err))
}

// sentence is err's message as a sentence: capitalized, with a full stop.
func sentence(err error) string {
	msg := strings.TrimSuffix(err.Error(), ".")
	r, n := utf8.DecodeRuneInString(msg)
	return string(unicode.ToUpper(r)) + msg[n:] + "."
}

// templateName is t as an app's block names it, with its version or commit.
func templateName(t templates.Template) string {
	switch {
	case t.Version != "":
		return t.ID + "@" + t.Version
	case t.Commit != "":
		return t.ID + "#" + t.Commit
	}
	return t.ID
}

// newInstallID is a random ID for an install: members who can't see each
// other's folders could pick the same name.
func newInstallID() string {
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b)
}

// mappingFlags are add's: the mapping given by flags and a --mapping file.
type mappingFlags struct {
	datasets, models, fields, values []string
	file                             string
}

func (f *mappingFlags) add(cmd *cobra.Command) {
	fs := cmd.Flags()
	fs.StringArrayVar(&f.datasets, "dataset", nil, "map a template dataset onto one of yours, as <template dataset>=<your dataset>. Several may map onto the same one")
	fs.StringArrayVar(&f.models, "model", nil, "map a model the apps' queries name onto one of yours, as <template model>=<your model>")
	fs.StringArrayVar(&f.fields, "field", nil, "map a template field onto a field of yours or an AQL expression, as <field>=<target>, the field as model.field or a bare dataset-level name, such as 'aov=net_revenue / orders_count'. A field a filter or date drill uses takes a field, not an expression")
	fs.StringArrayVar(&f.values, "value", nil, "map a value the apps compare a field with onto one of yours, as <field>:<value>=<your value>, such as orders.status:completed=delivered")
	fs.StringVar(&f.file, "mapping", "", "read the mapping from a JSON or YAML file with datasets, models, fields and values, as an app's template block writes it, and listed for a template without modeling. Flags override it")
}

// given is the mapping the flags give: the --mapping file's, with each
// --dataset, --model, --field and --value over it.
func (f mappingFlags) given() (templates.Mapping, error) {
	m := templates.Mapping{Datasets: map[string]string{}, Models: map[string]string{}, Fields: map[string]string{}, Values: map[string]map[string]string{}}
	if f.file != "" {
		content, err := os.ReadFile(f.file)
		if err != nil {
			return templates.Mapping{}, refused("--mapping", "invalid", sentence(fmt.Errorf("can't read --mapping: %w", err)))
		}
		var file templates.Mapping
		if err := strictYAML(content, &file); err != nil {
			return templates.Mapping{}, refused("--mapping", "invalid", fmt.Sprintf("%s isn't a mapping, an object of datasets, models, fields and values: %v.", f.file, err))
		}
		maps.Copy(m.Datasets, file.Datasets)
		maps.Copy(m.Models, file.Models)
		maps.Copy(m.Fields, file.Fields)
		maps.Copy(m.Values, file.Values)
		m.Listed = file.Listed
	}
	pairs := []struct {
		flag, example string
		values        []string
		into          map[string]string
	}{
		{"--dataset", "ecommerce=sales", f.datasets, m.Datasets},
		{"--model", "orders=orders_fact", f.models, m.Models},
		{"--field", "revenue=net_revenue", f.fields, m.Fields},
	}
	for _, p := range pairs {
		for _, v := range p.values {
			k, target, ok := strings.Cut(v, "=")
			if !ok || strings.TrimSpace(k) == "" || strings.TrimSpace(target) == "" {
				return templates.Mapping{}, refused(p.flag, "invalid", fmt.Sprintf("%s %q needs a name, an = sign and its target, such as %s %s.", p.flag, v, p.flag, p.example))
			}
			p.into[strings.TrimSpace(k)] = strings.TrimSpace(target)
		}
	}
	for _, v := range f.values {
		k, rest, ok := strings.Cut(v, ":")
		literal, value, ok2 := strings.Cut(rest, "=")
		if !ok || !ok2 || strings.TrimSpace(k) == "" {
			return templates.Mapping{}, refused("--value", "invalid", fmt.Sprintf("--value %q needs a field, a colon, the template's value, an = sign and yours, such as --value orders.status:completed=delivered.", v))
		}
		k = strings.TrimSpace(k)
		if m.Values[k] == nil {
			m.Values[k] = map[string]string{}
		}
		m.Values[k][literal] = value
	}
	return m, nil
}

// strictYAML reads content, YAML or JSON, into v, refusing keys v lacks.
func strictYAML(content []byte, v any) error {
	dec := yaml.NewDecoder(strings.NewReader(string(content)))
	dec.KnownFields(true)
	return dec.Decode(v)
}

// installFolder is where the apps of t go in the repo at dir: into, or apps/
// and the template's folder name. It must be under apps/, and not exist yet
// when apps go into it.
func installFolder(dir, into string, t templates.Template, apps bool) (string, error) {
	name := path.Base(t.ID)
	if local, ok := strings.CutPrefix(t.ID, "local:"); ok {
		name = local
	}
	folder := "apps/" + name
	if into != "" {
		folder = path.Clean(filepath.ToSlash(into))
		if !strings.HasPrefix(folder, "apps/") || !filepath.IsLocal(filepath.FromSlash(folder)) {
			return "", refused("--into", "invalid", fmt.Sprintf("Pick a folder under apps/ for --into, such as apps/%s, since anfra serve and publish find Data Apps there. %s isn't.", name, into))
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(folder))); apps && err == nil {
		return "", clierr.Precondition("%s exists already, and add never writes into a folder that exists. Pick another one with --into, such as --into %s-2.", folder, folder)
	}
	return folder, nil
}

// count is n of noun, a noun that takes an s for more than one.
func count(n int, noun string) string {
	return fmt.Sprintf("%d %s", n, plural(n, noun, noun+"s"))
}

// sortedKeys are m's keys, in order.
func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
