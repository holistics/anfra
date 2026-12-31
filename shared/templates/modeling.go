package templates

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// Compiler is anfra-node's aml.show, which compiles a repo's AML. anfra-node's
// client is one.
type Compiler interface {
	ShowAML(ctx context.Context, req anfranode.ShowRequest) (anfranode.ShowResult, error)
}

const (
	// compileTimeout is the longest one compile may take.
	compileTimeout = 90 * time.Second
	// templateRepoID is what anfra-node calls a template compiled alone.
	templateRepoID = "anfra-template"
	// maxModelingFiles, maxModeling and maxNesting cap a template's modeling
	// before it is compiled: how many files, how many bytes in all, and how
	// deep its brackets nest.
	maxModelingFiles = 500
	maxModeling      = 8 << 20
	maxNesting       = 64
)

// compiled is a repo's AML as anfra-node compiles it, at the index detail.
type compiled struct {
	version string
	// datasets are its datasets' digests, by fqn.
	datasets map[string]anfranode.ShowResourceDigests
	// models are the files its models are defined in, by fqn.
	models      map[string]string
	diagnostics []anfranode.CompileError
}

// compile compiles the repo at dir as anfra-node's repo id, with sources'
// dialects, and fails on any answer it can't read whole.
func (m Mapper) compile(ctx context.Context, id, dir string, sources map[string]anfranode.CompileDataSource) (compiled, error) {
	if m.Compiler == nil {
		return compiled{}, errors.New("modeling can't be checked without anfra-node's compiler")
	}
	ctx, cancel := context.WithTimeout(ctx, compileTimeout)
	defer cancel()
	res, err := m.Compiler.ShowAML(ctx, anfranode.ShowRequest{
		RepoRef: anfranode.RepoRef{RepoID: id, RepoPath: dir}, DataSources: sources, Detail: anfranode.ShowIndex, Digests: true,
	})
	if err != nil {
		return compiled{}, fmt.Errorf("compile the modeling: %w", err)
	}
	repo := res.Object.Repo
	if repo == nil || repo.Digests == nil {
		return compiled{}, errors.New("compile the modeling: anfra-node answered without the repo's digests")
	}
	c := compiled{version: repo.Digests.Version, datasets: map[string]anfranode.ShowResourceDigests{}, models: map[string]string{}, diagnostics: res.Diagnostics}
	for _, r := range repo.Digests.Resources {
		if r.Kind != "dataset" {
			return compiled{}, fmt.Errorf("compile the modeling: anfra-node answered a %s, which this anfra doesn't know", r.Kind)
		}
		c.datasets[r.ID] = r
	}
	for _, d := range repo.Datasets {
		if _, ok := c.datasets[d.Fqn]; !ok {
			return compiled{}, fmt.Errorf("compile the modeling: anfra-node answered no digests of the dataset %s", d.Fqn)
		}
	}
	for _, mo := range repo.Models {
		c.models[mo.Fqn] = mo.Location.File
	}
	return c, nil
}

// sourceDialects are sources as anfra-node takes them: a name and a dialect
// each.
func sourceDialects(sources ...[]DataSource) (map[string]anfranode.CompileDataSource, error) {
	out := map[string]anfranode.CompileDataSource{}
	for _, list := range sources {
		for _, ds := range list {
			var entry struct {
				Type string `yaml:"type"`
			}
			if err := yaml.Unmarshal(ds.Entry, &entry); err != nil {
				return nil, fmt.Errorf("read the data source %s: %w", ds.Name, err)
			}
			out[ds.Name] = anfranode.CompileDataSource{Name: ds.Name, DBType: entry.Type}
		}
	}
	return out, nil
}

// checkTemplateModeling compiles t's modeling alone, as A: it must compile
// with no diagnostic, so it names nothing of a repo's, and each of its
// datasets must query one of sources, the template's own.
func (m Mapper) checkTemplateModeling(ctx context.Context, t Template, sources []DataSource) (compiled, error) {
	files := map[string][]byte{}
	total := 0
	for p, content := range t.Files {
		if kindOf(p) != amlFile {
			continue
		}
		files[p] = content
		total += len(content)
		if depth := nesting(content); depth > maxNesting {
			return compiled{}, modelingError{p, 0, fmt.Sprintf("the template's %s nests brackets %d deep, and a template's modeling nests them at most %d deep", p, depth, maxNesting)}
		}
	}
	if len(files) > maxModelingFiles || total > maxModeling {
		return compiled{}, fmt.Errorf("the template's modeling is %d files of %d bytes, and a template's modeling is at most %d files of %d bytes", len(files), total, maxModelingFiles, maxModeling)
	}
	dir, err := os.MkdirTemp("", "anfra-template-")
	if err != nil {
		return compiled{}, err
	}
	defer os.RemoveAll(dir)
	if err := writeFiles(dir, files); err != nil {
		return compiled{}, err
	}
	dialects, err := sourceDialects(sources)
	if err != nil {
		return compiled{}, err
	}
	a, err := m.compile(ctx, templateRepoID, dir, dialects)
	if err != nil {
		return compiled{}, err
	}
	if len(a.diagnostics) > 0 {
		d := a.diagnostics[0]
		line := 0
		if d.Row != nil {
			line = *d.Row
		}
		return compiled{}, modelingError{d.FilePath, line, fmt.Sprintf("the template's modeling must compile on its own, naming nothing of your repo's, and it doesn't: %s", describe(d))}
	}
	for _, id := range slices.Sorted(maps.Keys(a.datasets)) {
		d := a.datasets[id]
		if len(d.RuntimeDeps) == 0 {
			return compiled{}, modelingError{d.Path, declLine(t.Files[d.Path], id, "Dataset"), fmt.Sprintf("the template's dataset %s (%s) queries a data source anfra-node can't tell", id, d.Path)}
		}
		for _, dep := range d.RuntimeDeps {
			if dep.Kind != "data_source" || !slices.ContainsFunc(sources, func(ds DataSource) bool { return ds.Name == dep.ID }) {
				return compiled{}, modelingError{d.Path, declLine(t.Files[d.Path], id, "Dataset"), fmt.Sprintf("the template's dataset %s (%s) reads the %s %s, and a template's datasets query only the template's own data source", id, d.Path, dep.Kind, dep.ID)}
			}
		}
	}
	return a, nil
}

// modelingError is why a template's modeling fails checkTemplateModeling,
// with the file and line of the template it is at, when it has them.
type modelingError struct {
	file string
	line int
	msg  string
}

func (e modelingError) Error() string { return e.msg }

// declLine is the 1-based line of aml that declares name as one of kinds, as
// "Dataset ecommerce {" or "metric revenue {", or 0 when none does.
func declLine(aml []byte, name string, kinds ...string) int {
	for i, line := range strings.Split(string(aml), "\n") {
		fields := strings.Fields(strings.ReplaceAll(line, "{", " { "))
		if len(fields) >= 2 && slices.Contains(kinds, fields[0]) && fields[1] == name {
			return i + 1
		}
	}
	return 0
}

// describe is a diagnostic as an error message says it.
func describe(d anfranode.CompileError) string {
	if d.Row != nil {
		return fmt.Sprintf("%s, line %d: %s", d.FilePath, *d.Row, d.Message)
	}
	return fmt.Sprintf("%s: %s", cmp.Or(d.FilePath, "the repo"), d.Message)
}

// nesting is how deep brackets nest in aml, outside its strings and comments.
func nesting(aml []byte) int {
	depth, deepest := 0, 0
	for i := 0; i < len(aml); i++ {
		switch c := aml[i]; {
		case c == '\'' || c == '"':
			for i++; i < len(aml) && aml[i] != c; i++ {
				if aml[i] == '\\' {
					i++
				}
			}
		case c == '/' && i+1 < len(aml) && aml[i+1] == '/':
			for i < len(aml) && aml[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(aml) && aml[i+1] == '*':
			end := strings.Index(string(aml[i+2:]), "*/")
			if end < 0 {
				return deepest
			}
			i += end + 3
		case c == '(' || c == '[' || c == '{':
			depth++
			deepest = max(deepest, depth)
		case c == ')' || c == ']' || c == '}':
			depth = max(depth-1, 0)
		}
	}
	return deepest
}

// writeFiles writes files, by slash-separated path, under dir.
func writeFiles(dir string, files map[string][]byte) error {
	for p, content := range files {
		f := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(f, content, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// copyAML copies every AML file under from to the same path under to, dot
// folders and node_modules included, so the copy compiles as from does. A
// symlink to a file is copied as the file.
func copyAML(from, to string) error {
	files := map[string][]byte{}
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.EqualFold(filepath.Ext(p), ".aml") {
			return nil
		}
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)], err = os.ReadFile(p) //nolint:gosec // G304: the user's own repo
		return err
	})
	if err != nil {
		return err
	}
	return writeFiles(to, files)
}

// checkOverlay compares c, the repo with the template's modeling laid over
// it, with b, the repo as it is, and a, the template's modeling alone. The
// template may add its own datasets and nothing else: c must give b's
// diagnostics, b's datasets as they are, and a's as they are.
func checkOverlay(a, b, c compiled) error {
	if a.version != c.version || b.version != c.version {
		return fmt.Errorf("anfra-node computed the digests in different ways (%s, %s, %s), so they can't be compared", a.version, b.version, c.version)
	}
	if d, ok := firstMissing(b.diagnostics, c.diagnostics); ok {
		return fmt.Errorf("with the template's modeling, your repo would no longer give this problem, so the template would change what your modeling means: %s", describe(d))
	}
	if d, ok := firstMissing(c.diagnostics, b.diagnostics); ok {
		return fmt.Errorf("with the template's modeling, your repo would give a new problem: %s", describe(d))
	}
	for _, id := range slices.Sorted(maps.Keys(c.datasets)) {
		want, ok := a.datasets[id]
		if !ok {
			want, ok = b.datasets[id]
		}
		switch {
		case !ok:
			return fmt.Errorf("with the template's modeling, your repo would gain the dataset %s (%s), which isn't the template's", id, c.datasets[id].Path)
		case !reflect.DeepEqual(want, c.datasets[id]):
			return fmt.Errorf("with the template's modeling, the dataset %s (%s) would compile differently", id, want.Path)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(b.datasets)) {
		if _, ok := c.datasets[id]; !ok {
			return fmt.Errorf("with the template's modeling, your repo would lose the dataset %s (%s)", id, b.datasets[id].Path)
		}
	}
	return nil
}

// firstMissing is the first of these that others doesn't have as many times.
func firstMissing(these, others []anfranode.CompileError) (anfranode.CompileError, bool) {
	left := slices.Clone(others)
	for _, d := range these {
		i := slices.IndexFunc(left, func(o anfranode.CompileError) bool { return reflect.DeepEqual(o, d) })
		if i < 0 {
			return d, true
		}
		left = slices.Delete(left, i, i+1)
	}
	return anfranode.CompileError{}, false
}

// ModelingModels are the models t's modeling defines, compiled alone as
// Apply compiles it: what Template.Models holds for a template no index
// describes, such as one read from a folder.
func (m Mapper) ModelingModels(ctx context.Context, t Template) ([]string, error) {
	sources, err := ParseDataSources(t.Files[DataSourcesFile])
	if err != nil {
		return nil, fmt.Errorf("the template's %s: %w", DataSourcesFile, err)
	}
	a, err := m.checkTemplateModeling(ctx, t, sources)
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(a.models)), nil
}
