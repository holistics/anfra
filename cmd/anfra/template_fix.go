package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/holistics/anfra/internal/command/validate"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/templates"
)

// templateFix is something to fix in an installed app before it works.
type templateFix struct {
	App     string `json:"app" doc:"the app's file in the repo"`
	Line    int    `json:"line"`
	Problem string `json:"problem"`
	// order is what the problem stops: 0 the app opening, 1 a query, 2 the
	// app's code.
	order int
}

// toFix is what to fix in the apps cs installs, each with its file and line:
// what keeps an app from opening first, then its queries, then the template's
// names in an app's code. It is the names Apply left unmapped, what anfra
// validate says of each app, and each name a query defines that its dataset
// has too, so that one may be read in place of the other.
func toFix(ctx context.Context, tools *templateTools, cs templates.Changeset) ([]templateFix, error) {
	fixes := []templateFix{}
	// addNew adds a problem on a line that has none yet: validate says of an
	// unmapped name what toFix says already.
	addNew := func(f templateFix) {
		if !slices.ContainsFunc(fixes, func(g templateFix) bool { return g.App == f.App && g.Line == f.Line }) {
			fixes = append(fixes, f)
		}
	}
	apps := map[string][]byte{}
	for p, content := range cs.Files {
		if repoformat.DataApp(p) {
			apps[p] = content
		}
	}
	for _, u := range cs.Unmapped {
		f := templateFix{App: u.App, Line: u.Line, order: 1, Problem: fmt.Sprintf("The template's %s %s is mapped onto none of yours. Replace it with yours", u.Kind, u.Name.Name)}
		if u.Kind == templates.ValueName {
			f.Problem = fmt.Sprintf("The template's value %q of %s is mapped onto none of yours. Replace it with one of your data's values", u.Name.Name, u.Field)
		}
		if u.Control {
			f.order, f.Problem = 0, f.Problem+", or the app doesn't open, since a filter or date drill uses it"
		}
		fixes = append(fixes, f)
	}
	clashes, err := definitionClashes(ctx, tools, apps)
	if err != nil {
		return nil, err
	}
	for _, f := range clashes {
		addNew(f)
	}
	for _, app := range sortedKeys(apps) {
		for _, issue := range validate.AppProblems(ctx, tools.cc, map[string][]byte{app: apps[app]})[app] {
			addNew(templateFix{App: app, Line: issue.Line, Problem: issue.Message, order: 1})
		}
	}
	for _, c := range cs.InCode {
		f := templateFix{App: c.App, Line: c.Line, order: 2, Problem: fmt.Sprintf("The app's code names the template's %s %s, which add doesn't rewrite", c.Kind, c.Name.Name)}
		if c.Target != "" {
			f.Problem += ". Replace it with " + c.Target
		}
		fixes = append(fixes, f)
	}
	slices.SortStableFunc(fixes, func(a, b templateFix) int {
		return cmp.Or(cmp.Compare(a.order, b.order), cmp.Compare(a.App, b.App), cmp.Compare(a.Line, b.Line))
	})
	return fixes, nil
}

// definitionClashes are the names the declared queries of apps define, such
// as a column, a const or a metric, that the query's dataset has too, unless
// the name stands for that very field (revenue: revenue). Either compiler can
// read the dataset's in place of the query's, or the other way round, which
// gives a wrong number with no error.
func definitionClashes(ctx context.Context, tools *templateTools, apps map[string][]byte) ([]templateFix, error) {
	var fixes []templateFix
	for _, app := range sortedKeys(apps) {
		d, _ := repoformat.ReadAppDeclaration(apps[app])
		if d == nil {
			continue
		}
		for _, name := range sortedKeys(d.Queries) {
			q := d.Queries[name]
			names, err := tools.catalog.Names(ctx, q.Dataset)
			if err != nil {
				return nil, err
			}
			if names == nil {
				continue
			}
			refs, err := tools.mapper.Parser.AQLReferences(ctx, anfranode.AQLReferencesRequest{AQL: q.AQL, Options: &anfranode.AQLReferencesOptions{UseV2Compiler: tools.v2}})
			if err != nil {
				return nil, fmt.Errorf("read the query %s of %s: %w", name, app, err)
			}
			for _, def := range refs.Definitions {
				full := def.Name
				if def.Model != "" {
					full = def.Model + "." + def.Name
				}
				if !names[full] || def.Field == full {
					continue
				}
				line := d.AQLLine(name, 1+strings.Count(q.AQL[:min(def.Span.Start, len(q.AQL))], "\n"))
				fixes = append(fixes, templateFix{App: app, Line: line, order: 1, Problem: fmt.Sprintf(
					"queries.%s defines %s as a %s, and your dataset %s has a field %s, so one can be read in place of the other. Rename it in the query", name, def.Name, def.Kind, q.Dataset, full)})
			}
		}
	}
	return fixes, nil
}

// openHints say to open each app cs installs whose code anfra can't check: one
// with no app declaration, or more in its code than its declaration.
func openHints(cs templates.Changeset) []string {
	var hints []string
	for _, p := range sortedKeys(cs.Files) {
		if !repoformat.DataApp(p) {
			continue
		}
		d, _ := repoformat.ReadAppDeclaration(cs.Files[p])
		if mixed, _ := repoformat.AppIsMixed(cs.Files[p]); d == nil || mixed {
			hints = append(hints, fmt.Sprintf("Open %s in anfra serve to check it: anfra can't check what its code queries.", p))
		}
	}
	return hints
}
