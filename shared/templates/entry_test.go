package templates_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/templates"
)

// refundsApp is an imperative app with a template params block.
const refundsApp = "<!doctype html>\n" +
	`<html><head><meta name="anfra-datasets" content="ecommerce_refunds">` + "\n" +
	`<script type="application/anfra-template-params">` + "\n" +
	"{ \"datasets\": { \"refunds\": `ecommerce_refunds` }, \"fields\": { \"reason\": `ecommerce_returns.reason` } }\n" +
	"</script></head>\n" +
	"<body><script>const { datasets: D, fields: F } = Anfra.templateParams();</script></body></html>\n"

// codeApp is an imperative app that names its fields only in its code.
const codeApp = "<!doctype html>\n" +
	`<html><head><meta name="anfra-datasets" content="ecommerce"></head>` + "\n" +
	"<body><script>Anfra.createApp().createQuery('q', { dataset: 'ecommerce', aql: \"explore { dimensions { a: ecommerce_orders.id } }\" });</script></body></html>\n"

// entry is the index entry of the template shop, files, with each text
// field's samples its name.
func entry(t *testing.T, files map[string]string) templates.IndexEntry {
	t.Helper()
	repo := templatesRepo(t, map[string]map[string]string{"shop": files})
	tpl, err := templates.ReadTemplate(os.DirFS(repo), "shop")
	if err != nil {
		t.Fatal(err)
	}
	e, err := checker(t).Entry(context.Background(), tpl, func(_ context.Context, dataset, field string) ([]string, error) {
		return []string{dataset + ":" + field}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// followsSchema fails t unless e, in an index with a release, follows
// index.schema.json.
func followsSchema(t *testing.T, e templates.IndexEntry) {
	t.Helper()
	body, err := os.ReadFile("index.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var schema jsonschema.Schema
	if err := jsonkit.Unmarshal(body, &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	e.Latest, e.UpdatedAt = "1.0.0", "2026-01-01T00:00:00Z"
	e.Releases = []templates.Release{{Version: "1.0.0", Hash: "h1:" + strings.Repeat("A", 43) + "=", Tarball: "https://github.com/acme/t/releases/download/shop%401.0.0/shop_v1.0.0.tar.gz"}}
	doc, err := jsonkit.Marshal(templates.Index{Templates: map[string]templates.IndexEntry{"acme/t/shop": e}})
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := jsonkit.Unmarshal(doc, &v); err != nil {
		t.Fatal(err)
	}
	if err := resolved.Validate(v); err != nil {
		t.Fatalf("the entry doesn't follow index.schema.json: %v\n%s", err, doc)
	}
}

func TestEntryReadsWhatAppsUseFromTheirDeclarationsAndBlocks(t *testing.T) {
	files := cleanTemplate(t)
	files["apps/refunds.html"] = refundsApp
	files["apps/code.html"] = codeApp
	files["anfra-template.json"] = strings.Replace(cleanManifest, `"apps/overview.html"]`, `"apps/overview.html", "apps/refunds.html", "apps/code.html"]`, 1)
	e := entry(t, files)
	followsSchema(t, e)

	apps := map[string]templates.AppFile{}
	for _, a := range e.Parts.Apps {
		apps[a.Path] = a
	}
	if a := apps["apps/overview.html"]; a.Unmappable || !slices.Equal(a.Datasets, []string{"ecommerce"}) {
		t.Errorf("overview.html is %+v", a)
	}
	if a := apps["apps/refunds.html"]; a.Unmappable || !slices.Equal(a.Datasets, []string{"ecommerce_refunds"}) {
		t.Errorf("refunds.html is %+v", a)
	}
	if a := apps["apps/code.html"]; !a.Unmappable {
		t.Errorf("code.html is %+v, mappable", a)
	}
	if want := []string{"ecommerce_orders.created_at", "ecommerce_orders.status", "revenue", "total_orders"}; !slices.Equal(e.Datasets["ecommerce"], want) {
		t.Errorf("ecommerce's fields are %v, want %v", e.Datasets["ecommerce"], want)
	}
	if want := []string{"ecommerce_returns.reason"}; !slices.Equal(e.Datasets["ecommerce_refunds"], want) {
		t.Errorf("ecommerce_refunds' fields are %v, want %v", e.Datasets["ecommerce_refunds"], want)
	}
	if _, ok := e.Fields["ecommerce_orders.id"]; ok {
		t.Error("the index reads a field from an app's code")
	}
	if want := []string{"ecommerce_orders", "ecommerce_returns"}; !slices.Equal(e.Models, want) {
		t.Errorf("models are %v, want %v", e.Models, want)
	}
	if r := e.Fields["revenue"]; r.Kind != templates.Metric || r.Description != "Order totals" || r.Definition == "" {
		t.Errorf("revenue is %+v", r)
	}
	if s := e.Fields["ecommerce_orders.status"]; s.Kind != templates.Dimension || s.Type != "text" || !slices.Equal(s.Samples, []string{"ecommerce:ecommerce_orders.status"}) {
		t.Errorf("ecommerce_orders.status is %+v", s)
	}
}

func TestEntryOfAnExplorer(t *testing.T) {
	e := entry(t, map[string]string{
		"anfra-template.json": `{"title":"Explorer","description":"Any dataset.","version":"1.0.0","category":"tool","apps":["apps/explore.html"]}`,
		"preview.png":         "png",
		"apps/explore.html":   `<html><head><meta name="anfra-datasets" content=""></head><body></body></html>`,
	})
	followsSchema(t, e)
	if len(e.Parts.Apps) != 1 || e.Parts.Apps[0].Unmappable || len(e.Parts.Apps[0].Datasets) != 0 || len(e.Fields) != 0 || len(e.Models) != 0 {
		t.Errorf("entry %+v", e)
	}
}
