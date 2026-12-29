package validate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

func TestTemplateReports(t *testing.T) {
	const page = `<head><meta name="anfra-datasets" content="sales"></head>`
	overview, err := templates.WithAppBlock([]byte(page), templates.AppBlock{
		Install: "k7f3q9x2", Parts: []string{"apps"},
		Provenance: templates.Provenance{
			Template: "acme/anfra-templates/sales", File: "apps/overview.html", Hash: templates.Hash([]byte(page)),
			Mapping: templates.Mapping{Datasets: map[string]string{"ecommerce": "sales"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	const broken = `<script type="application/anfra-template">{</script>`
	explorer, err := templates.WithAppBlock([]byte(page), templates.AppBlock{
		Install: "k7f3q9x2", Parts: []string{"apps"},
		Provenance: templates.Provenance{
			Template: "acme/anfra-templates/catalog", File: "apps/catalog.html", Hash: templates.Hash([]byte(page)),
			Mapping: templates.Mapping{Listed: []string{"sales"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		files map[string]string
		globs []string
		// want is the file each warning is on, and what it has to say.
		want map[string]string
	}{
		"unedited":           {files: map[string]string{"apps/sales/overview.html": string(overview)}},
		"moved and edited":   {files: map[string]string{"apps/finance/mine.html": string(overview) + "<h1>Mine</h1>"}},
		"no longer used":     {files: map[string]string{"apps/a.html": strings.Replace(string(overview), `content="sales"`, `content=""`, 1)}, want: map[string]string{"apps/a.html": `"sales"`}},
		"broken":             {files: map[string]string{"apps/a.html": broken}, want: map[string]string{"apps/a.html": "can't be read"}},
		"broken, unselected": {files: map[string]string{"apps/a.html": broken, "apps/b.html": page}, globs: []string{"apps/b.html"}},
		"a second block":     {files: map[string]string{"apps/a.html": string(overview) + broken}, want: map[string]string{"apps/a.html": "second"}},
		"a copy": {
			files: map[string]string{"apps/a.html": string(overview), "apps/z/copy.html": string(overview)},
			want:  map[string]string{"apps/a.html": "apps/a.html, apps/z/copy.html"},
		},
		"a copy selected": {
			files: map[string]string{"apps/a.html": string(overview), "apps/z/copy.html": string(overview)}, globs: []string{"apps/z"},
			want: map[string]string{"apps/z/copy.html": "apps/a.html, apps/z/copy.html"},
		},
		"an explorer listing some datasets": {
			files: map[string]string{"apps/catalog.html": string(explorer)},
			want:  map[string]string{"apps/catalog.html": `dataset finance, so it can't use it. To let it, add it to its <meta name="anfra-datasets">`},
		},
		"an app mapped onto some datasets": {files: map[string]string{"apps/a.html": string(overview)}},
		"a copy unselected": {
			files: map[string]string{"apps/a.html": string(overview), "apps/b.html": string(overview)}, globs: []string{"models"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for rel, content := range c.files {
				p := filepath.Join(dir, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			got := templateReports(dir, dataApps(dir), c.globs, map[string]bool{"sales": true, "finance": true})
			if len(got) != len(c.want) {
				t.Fatalf("got %+v, want %d warnings", got, len(c.want))
			}
			for _, r := range got {
				if want, ok := c.want[r.FilePath]; !ok || r.Severity != "warning" || r.Validator != "data_app" || !strings.Contains(r.Message, want) {
					t.Errorf("got %+v, want warnings %q", r, c.want)
				}
			}
		})
	}
}
