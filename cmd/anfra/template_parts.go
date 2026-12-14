package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/cliui"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/publish"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/shared/templates"
)

// partFlagsGiven reports whether cmd's flags pick parts: --apps, --modeling
// or --data.
func partFlagsGiven(cmd *cobra.Command) bool {
	fs := cmd.Flags()
	return fs.Changed("apps") || fs.Changed("modeling") || fs.Changed("data")
}

// pickParts are the parts to install of t: those the flags pick, else, in a
// terminal, those the user ticks of the checklist, which starts with ticked,
// else ticked. Apps not given by --apps are ticked's. input is the command's
// one reader of answers: a second would race it for the next line typed.
func pickParts(cmd *cobra.Command, input publish.Input, t templates.Template, f templateFlags, title string, ticked templates.Parts) (templates.Parts, error) {
	shipped := t.Shipped()
	if partFlagsGiven(cmd) {
		parts := templates.Parts{Apps: ticked.Apps, Modeling: f.modeling, Data: f.data}
		if cmd.Flags().Changed("apps") {
			apps, err := appsPicked(f.apps, shipped.Apps)
			if err != nil {
				return templates.Parts{}, err
			}
			parts.Apps = apps
		}
		return parts, checkParts(parts, shipped)
	}
	terminal := newAuthTerminal(cmd.InOrStdin(), cmd.ErrOrStderr())
	if !terminal.interactive || len(shipped.Apps) < 2 && !shipped.Modeling {
		return ticked, nil
	}
	return askParts(terminal.out, input, title, t, ticked)
}

// checkParts refuses a selection of parts phase 1 doesn't install, saying
// which flag to change.
func checkParts(parts, shipped templates.Parts) error {
	switch {
	case parts.Data && !parts.Modeling:
		return refused("--data", "invalid", "--data needs --modeling: the data is what the template's models query. Add --modeling.")
	case len(parts.Apps) == 0 && !parts.Modeling:
		return refused("--apps", "invalid", "--apps none leaves nothing to install: pick at least one app, or add --modeling --data for the template's modeling and data alone.")
	case parts.Modeling && !shipped.Modeling:
		return refused("--modeling", "invalid", "The template ships no modeling: its apps build their queries from your datasets. Drop --modeling and --data.")
	case parts.Modeling && !parts.Data:
		return refused("--modeling", "phase_2", "--modeling without --data maps the template's models onto your warehouse, which comes in phase 2. Add --data to run them on the template's data.")
	}
	return nil
}

// askParts shows the parts of t as a checklist, starting with ticked, and
// asks which to tick or untick. Data needs Modeling: unticking Modeling
// unticks it. Modeling without Data comes in phase 2.
func askParts(out io.Writer, input publish.Input, title string, t templates.Template, ticked templates.Parts) (templates.Parts, error) {
	shipped := t.Shipped()
	mark := func(on bool) string {
		if on {
			return "[x]"
		}
		return "[ ]"
	}
	fmt.Fprintf(out, "%s\n  Apps\n", cliui.SafeText(title))
	for i, a := range shipped.Apps {
		fmt.Fprintf(out, "    %s %d. %s\n", mark(slices.Contains(ticked.Apps, a)), i+1, cliui.SafeText(a))
	}
	modelingRow, dataRow := 0, 0
	if shipped.Modeling {
		modelingRow, dataRow = len(shipped.Apps)+1, len(shipped.Apps)+2
		fmt.Fprintf(out, "  %s %d. Modeling   %s\n", mark(ticked.Modeling), modelingRow, strings.Join(stackPaths(t, isModeling), ", "))
		fmt.Fprintf(out, "  %s %d. Data       %s, needs Modeling\n", mark(ticked.Data), dataRow, strings.Join(stackPaths(t, isData), ", "))
		fmt.Fprintln(out, "  Modeling without Data, which maps the models onto your warehouse, comes in phase 2.")
	}
	answer, _ := input("Parts to tick or untick, by number, such as 2 or 1,3 (Enter: as they are):")
	picked := templates.Parts{Apps: slices.Clone(ticked.Apps), Modeling: ticked.Modeling, Data: ticked.Data}
	last := len(shipped.Apps)
	if shipped.Modeling {
		last = dataRow
	}
	for _, n := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
		i, err := strconv.Atoi(n)
		switch {
		case err != nil || i < 1 || i > last:
			return templates.Parts{}, clierr.Precondition("%s isn't the number of a part: they are 1 to %d.", n, last)
		case i == modelingRow:
			picked.Modeling = !picked.Modeling
		case i == dataRow:
			picked.Data = !picked.Data
		default:
			if j := slices.Index(picked.Apps, shipped.Apps[i-1]); j >= 0 {
				picked.Apps = slices.Delete(picked.Apps, j, j+1)
			} else {
				picked.Apps = append(picked.Apps, shipped.Apps[i-1])
			}
		}
	}
	if !picked.Modeling {
		picked.Data = false
	}
	slices.Sort(picked.Apps)
	switch {
	case len(picked.Apps) == 0 && !picked.Modeling:
		return templates.Parts{}, clierr.Precondition("Nothing is ticked, so nothing was changed. Tick at least one app, or Modeling and Data.")
	case picked.Modeling && !picked.Data:
		return templates.Parts{}, clierr.Precondition("Modeling without Data maps the models onto your warehouse, which comes in phase 2, so nothing was changed. Tick Data too, or untick Modeling.")
	}
	return picked, nil
}

func isModeling(p string) bool {
	return strings.HasPrefix(p, "models/") || strings.HasPrefix(p, "datasets/")
}

func isData(p string) bool {
	return strings.HasPrefix(p, "example-data/")
}

// stackPaths are the paths of t's files of a part, as the checklist shows
// them: the data with its size.
func stackPaths(t templates.Template, of func(string) bool) []string {
	var paths []string
	for _, p := range slices.Sorted(maps.Keys(t.Files)) {
		switch {
		case !of(p):
		case isData(p):
			paths = append(paths, fmt.Sprintf("%s (%s)", p, size(len(t.Files[p]))))
		default:
			paths = append(paths, p)
		}
	}
	return paths
}

// size is n bytes as the checklist shows it.
func size(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// templateRepoOf is the repo at dir as Resolve sets an install against it:
// its AML files, its files at the changeset's paths and its data sources.
func templateRepoOf(dir string, cs templates.Changeset) (templates.Repo, error) {
	r := templates.Repo{Files: map[string][]byte{}}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if d.IsDir() || filepath.Ext(p) != ".aml" {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		r.Files[filepath.ToSlash(rel)], err = os.ReadFile(p) //nolint:gosec // G304: the repo's own AML
		return err
	})
	if err != nil {
		return templates.Repo{}, err
	}
	files, err := readRepoFiles(dir, slices.Collect(maps.Keys(cs.Files)))
	if err != nil {
		return templates.Repo{}, err
	}
	maps.Copy(r.Files, files)
	for _, p := range dataSourceFiles() {
		content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p))) //nolint:gosec // G304: the repo's data sources
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return templates.Repo{}, err
		}
		r.DataSources = content
		break
	}
	return r, nil
}

// dataSourceFiles are the repo's data source files, relative to its root:
// data_sources.yml, then its committed example.
func dataSourceFiles() []string {
	p := repo.ConfigDirName + "/" + datasource.FileName
	return []string{p, p + ".example"}
}

// stackWritten is how an install's modeling and data stand against the repo:
// the files to write, the files it reuses, and the data sources to add.
type stackWritten struct {
	files       map[string][]byte
	reused      []string
	dataSources []templates.DataSource
}

// resolveStack sets the modeling and data of cs against the repo at dir:
// a clash refuses the install, naming each, and what the repo has already
// is reused, not written. The apps are written as they are.
func resolveStack(dir string, cs templates.Changeset) (stackWritten, error) {
	r, err := templateRepoOf(dir, cs)
	if err != nil {
		return stackWritten{}, err
	}
	res, err := templates.Resolve(cs, r)
	if err != nil {
		return stackWritten{}, templateFailed(err)
	}
	w := stackWritten{files: maps.Clone(cs.Files)}
	var clashes []string
	for _, f := range res.Files {
		switch f.Status {
		case templates.Clash:
			clashes = append(clashes, fmt.Sprintf("  %s: %s", f.Name, f.Reason))
		case templates.Reused:
			delete(w.files, f.Name)
			w.reused = append(w.reused, f.Name)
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
		return stackWritten{}, clierr.Precondition("The template's modeling and data clash with your repo's, and the install never writes over them:\n%s\nRename or move yours, or install the apps alone, mapped onto your datasets.", strings.Join(clashes, "\n"))
	}
	return w, nil
}

// write writes w into the repo at dir: its files, and its data sources into
// data_sources.yml and its example, each adding those it lacks.
func (w stackWritten) write(dir string) error {
	if err := writeChangeset(dir, w.files, nil); err != nil {
		return err
	}
	if len(w.dataSources) == 0 {
		return nil
	}
	return editDataSources(dir, func(content []byte) ([]byte, error) {
		have, err := templates.ParseDataSources(content)
		if err != nil {
			return nil, err
		}
		var lacking []templates.DataSource
		for _, ds := range w.dataSources {
			if !slices.ContainsFunc(have, func(h templates.DataSource) bool { return h.Name == ds.Name }) {
				lacking = append(lacking, ds)
			}
		}
		return templates.AddDataSources(content, lacking)
	})
}

// removeDataSourcesOf removes from the repo at dir's data source files the
// data sources that read one of the files deleted.
func removeDataSourcesOf(dir string, deleted []string) error {
	return editDataSources(dir, func(content []byte) ([]byte, error) {
		out, _, err := templates.RemoveDataSourcesOf(content, deleted)
		return out, err
	})
}

// editDataSources rewrites each data source file of the repo at dir with
// edit, one missing taken as empty.
func editDataSources(dir string, edit func([]byte) ([]byte, error)) error {
	for i, p := range dataSourceFiles() {
		full := filepath.Join(dir, filepath.FromSlash(p))
		content, err := os.ReadFile(full) //nolint:gosec // G304: the repo's data sources
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		out, err := edit(content)
		if err != nil {
			return clierr.Precondition("Can't change %s: %v.", p, err)
		}
		if string(out) == string(content) {
			continue
		}
		mode := os.FileMode(0o644)
		if i == 0 {
			mode = 0o600 // credentials
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(full, out, mode); err != nil {
			return err
		}
	}
	return nil
}
