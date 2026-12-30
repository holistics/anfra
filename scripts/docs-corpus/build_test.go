package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/jsonkit"
)

// testBundle is a bundle to write for a test: its pages, by file under
// pages/, and the pages its export left out.
type testBundle struct {
	name, source string
	mounts       []string
	pages        map[string]string
	excluded     []map[string]string
}

// write writes the bundle into a folder of dir, as `pnpm export-docs` would.
func (b testBundle) write(t *testing.T, dir string) bundleDir {
	t.Helper()
	root := filepath.Join(dir, b.name)
	writeFile := func(name string, data []byte) {
		t.Helper()
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeJSON := func(name string, v any) {
		t.Helper()
		data, err := jsonkit.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(name, data)
	}
	writeJSON("bundle.json", map[string]any{
		"format": 1, "source": b.source, "bundle": b.name, "audience": "agent", "mounts": b.mounts, "commit": "abc123",
	})
	writeJSON("folders.json", []map[string]string{{"path": "/", "title": b.name}})
	writeJSON("docs-report.json", map[string]any{"included": len(b.pages), "excluded": b.excluded, "warnings": []string{}})
	for file, body := range b.pages {
		writeFile("pages/"+file, []byte(body))
	}
	return bundleDir{name: b.name, source: b.source, dir: root}
}

func page(title, body string, frontmatter ...string) string {
	return "---\ntitle: " + title + "\ndescription: About " + title + ".\nweb_url: https://example.com/" + title + "\n" +
		strings.Join(frontmatter, "\n") + "\n---\n\n" + body
}

// testBundles are an amql bundle and an anfra bundle whose pages link to
// each other.
func testBundles() []testBundle {
	return []testBundle{
		{
			name: "amql-guides", source: "amql", mounts: []string{"/"},
			pages: map[string]string{
				"index.md":             page("AMQL", "Start with [running totals](amql:/aql/running-total#syntax).\n"),
				"aql/running-total.md": page("Running totals", "## Syntax\n\nrunning_total(metric)\n", "aliases:\n  - /aql/cumulative"),
			},
		},
		{
			name: "anfra-docs", source: "anfra", mounts: []string{"/"},
			pages: map[string]string{
				"index.md": page("anfra", "Write a [running total](amql:/aql/running-total) and [see this](anfra:/#nowhere).\n"),
			},
			excluded: []map[string]string{{"id": "anfra:/legal/terms", "file": "content/docs/legal/terms.mdx", "reason": "visibility: humans on the folder legal"}},
		},
	}
}

func buildBundles(t *testing.T, bundles []testBundle) (problemList, report, []string) {
	t.Helper()
	dir := t.TempDir()
	var dirs []bundleDir
	for _, b := range bundles {
		dirs = append(dirs, b.write(t, dir))
	}
	corpus, rep, err := build(dirs)
	if err == nil {
		var ids []string
		for _, p := range corpus.Pages {
			ids = append(ids, p.ID)
		}
		return nil, rep, ids
	}
	problems, ok := err.(problemList)
	if !ok {
		t.Fatalf("build failed with %v, want a list of problems", err)
	}
	return problems, rep, nil
}

func TestBuild(t *testing.T) {
	problems, rep, ids := buildBundles(t, testBundles())
	if problems != nil {
		t.Fatalf("build failed:\n%s", problems)
	}
	if want := []string{"amql:/", "amql:/aql/running-total", "anfra:/"}; !slices.Equal(ids, want) {
		t.Errorf("pages = %v, want %v", ids, want)
	}
	var excluded []string
	for _, p := range rep.Pages {
		if !p.Included {
			excluded = append(excluded, p.ID+": "+p.Reason)
		}
	}
	if want := []string{"anfra:/legal/terms: visibility: humans on the folder legal"}; !slices.Equal(excluded, want) {
		t.Errorf("the report's excluded pages = %v, want %v", excluded, want)
	}
	// The fixture defines no AML types, which names warns of.
	warnings := slices.DeleteFunc(rep.Warnings, func(w string) bool { return strings.HasPrefix(w, "scripts/docs-corpus/names.go: ") })
	if want := []string{`anfra-docs: pages/index.md:8: links to anfra:/#nowhere, but anfra:/ has no heading with the anchor "nowhere".`}; !slices.Equal(warnings, want) {
		t.Errorf("warnings = %q, want %q", warnings, want)
	}
}

func TestBuildNames(t *testing.T) {
	bundles := testBundles()
	maps.Copy(bundles[0].pages, map[string]string{
		"reference/aql/functions/time/running_total.md":     page("running_total", "## Syntax\n\nrunning_total(metric)\n"),
		"reference/aql/functions/lod/dimensionalize.md":     page("dimensionalize (previously exact_grains)", "Text.\n"),
		"reference/aql/functions/table.md":                  page("Table Functions", "Text.\n"),
		"reference/aql/functions/inline/logic-functions.md": page("Logical Functions", "## Functions\n\n### average (alias: avg)\n\nText.\n\n### case when\n\nText.\n"),
		"reference/aql/error-reference.md":                  page("Errors", "## ERR-104: Fanout detected [#ERR-104]\n\nText.\n\n## WARN-300: Should follow group [#ERR-300]\n\nText.\n"),
		"reference/aml/objects/dataset.md": page("AML Dataset", "## Parameter definition\n\n| Parameter name | Description |\n| - | - |\n"+
			"| label | The label |\n| [models](amql:/aql/running-total) | The models |\n\n## Example\n\n| Parameter name | Description |\n| - | - |\n| other | Not a field |\n"),
		"reference/aml/objects/model/field.md": page("AML Model Fields", "## Dimension\n\n### Parameter definition\n\n| Parameter name | Description |\n| - | - |\n| `label` | The label |\n\n"+
			"## Measure\n\n### Parameter definition\n\n| Parameter name | Required | Description |\n| - | - | - |\n"+
			"| aggregation_type | Yes | **How** to [aggregate](amql:/aql/running-total): `'sum' \\| 'max'` |\n"),
	})
	dir := t.TempDir()
	var dirs []bundleDir
	for _, b := range bundles {
		dirs = append(dirs, b.write(t, dir))
	}
	corpus, _, err := build(dirs)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range corpus.Names {
		s := n.Kind + " " + n.Name + ": " + n.ID
		if n.About != "" {
			s += " (" + n.About + ")"
		}
		got = append(got, s)
	}
	want := []string{
		"function average: amql:/reference/aql/functions/inline/logic-functions#average-alias-avg",
		"function avg: amql:/reference/aql/functions/inline/logic-functions#average-alias-avg",
		"function case when: amql:/reference/aql/functions/inline/logic-functions#case-when",
		"type Dataset: amql:/reference/aml/objects/dataset",
		"field Dataset.label: amql:/reference/aml/objects/dataset#parameter-definition (The label)",
		"field Dataset.models: amql:/reference/aml/objects/dataset#parameter-definition (The models)",
		"type Dimension: amql:/reference/aml/objects/model/field#dimension",
		"field Dimension.label: amql:/reference/aml/objects/model/field#parameter-definition (The label)",
		"function dimensionalize: amql:/reference/aql/functions/lod/dimensionalize",
		"error ERR-104: amql:/reference/aql/error-reference#ERR-104",
		"function exact_grains: amql:/reference/aql/functions/lod/dimensionalize",
		"type Measure: amql:/reference/aml/objects/model/field#measure",
		"field Measure.aggregation_type: amql:/reference/aml/objects/model/field#parameter-definition-1 (How to aggregate: 'sum' | 'max')",
		"function running_total: amql:/reference/aql/functions/time/running_total",
		"error WARN-300: amql:/reference/aql/error-reference#ERR-300",
	}
	if !slices.Equal(got, want) {
		t.Errorf("names:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestBuildFails(t *testing.T) {
	tests := []struct {
		name   string
		change func(bundles []testBundle) []testBundle
		want   string
	}{
		{
			name: "a link to a page that doesn't exist",
			change: func(bundles []testBundle) []testBundle {
				bundles[1].pages["index.md"] = page("anfra", "Intro.\n\nSee [moving medians](amql:/aql/moving-median).\n")
				return bundles
			},
			want: "anfra-docs: pages/index.md:10: links to amql:/aql/moving-median, which isn't a page in the docs.",
		},
		{
			name: "a link to a page's old path",
			change: func(bundles []testBundle) []testBundle {
				bundles[1].pages["index.md"] = page("anfra", "See [cumulative](amql:/aql/cumulative).\n")
				return bundles
			},
			want: "anfra-docs: pages/index.md:8: links to amql:/aql/cumulative, which is now amql:/aql/running-total. Link to amql:/aql/running-total instead.",
		},
		{
			name: "two pages with one id",
			change: func(bundles []testBundle) []testBundle {
				bundles[0].pages["aql/running-total/index.md"] = page("Running totals again", "Text.\n")
				return bundles
			},
			want: "amql-guides: pages/aql/running-total/index.md and amql-guides: pages/aql/running-total.md are both the page amql:/aql/running-total.",
		},
		{
			name: "two bundles of one source that claim the same pages",
			change: func(bundles []testBundle) []testBundle {
				return append(bundles, testBundle{
					name: "amql-reference", source: "amql", mounts: []string{"/reference/aql/functions/"},
					pages: map[string]string{"reference/aql/functions/rank.md": page("rank", "Text.\n")},
				})
			},
			want: "amql-guides and amql-reference both claim the pages under amql:/reference/aql/functions/, because their mounts / and /reference/aql/functions/ overlap.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			problems, _, _ := buildBundles(t, tt.change(testBundles()))
			if !slices.Contains(problems, tt.want) {
				t.Errorf("problems:\n%s\nwant one of them to be:\n%s", problems, tt.want)
			}
		})
	}
}
