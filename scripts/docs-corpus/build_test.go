package main

import (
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
	if want := []string{`anfra-docs: pages/index.md:8: links to anfra:/#nowhere, but anfra:/ has no heading with the anchor "nowhere".`}; !slices.Equal(rep.Warnings, want) {
		t.Errorf("warnings = %q, want %q", rep.Warnings, want)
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
