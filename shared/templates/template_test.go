package templates_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/templates"
)

// fixture is the template under testdata/<name>, as a fetch returns it.
func fixture(t *testing.T, name string) templates.Template {
	t.Helper()
	read, err := templates.ReadTemplate(os.DirFS(filepath.Join("testdata", name)), ".")
	if err != nil {
		t.Fatal(err)
	}
	return templates.Template{
		ID: "acme/anfra-templates/" + name, Version: "1.2.0", Commit: "3f2a9c1", Files: read.Files, Described: true,
		Fields: map[string]templates.Field{
			"ecommerce_orders.status": {
				Kind: templates.Dimension, Type: "text", Datasets: []string{"ecommerce"},
				Label: "Status", Description: "Where the order is in its lifecycle",
				Values: map[string]string{"completed": "Order paid and delivered"},
			},
			"ecommerce_orders.created_at": {
				Kind: templates.Dimension, Type: "datetime", Datasets: []string{"ecommerce"},
				Label: "Created at", Description: "When the order was placed", Synonyms: []string{"order date", "placed at"},
			},
			"ecommerce_orders.id": {
				Kind: templates.Dimension, Type: "number", Datasets: []string{"ecommerce"}, Label: "ID",
			},
			"ecommerce_orders.total": {
				Kind: templates.Dimension, Type: "number", Datasets: []string{"ecommerce"},
				Label: "Total", Description: "Order amount, including tax", Synonyms: []string{"amount", "order value"},
			},
			"revenue": {
				Kind: templates.Metric, Type: "number", Datasets: []string{"ecommerce"},
				Label: "Revenue", Description: "Net of refunds, excluding tax", Synonyms: []string{"net sales", "net revenue"},
				Definition: "sum(ecommerce_orders.total)",
			},
			"total_orders": {
				Kind: templates.Metric, Type: "number", Datasets: []string{"ecommerce"},
				Label: "Orders", Description: "Number of orders", Synonyms: []string{"order count"},
				Definition: "count(ecommerce_orders.id)",
			},
			"aov": {
				Kind: templates.Metric, Type: "number", Datasets: []string{"ecommerce"},
				Label: "AOV", Description: "Revenue per order", Synonyms: []string{"average order value"},
				Definition: "revenue / total_orders",
			},
			"ecommerce_returns.reason": {
				Kind: templates.Dimension, Type: "text", Datasets: []string{"ecommerce_refunds"},
				Label: "Reason", Description: "Why the order was returned", Synonyms: []string{"return reason"},
				Values: map[string]string{"damaged": "Arrived broken", "late": "Arrived after the promised date"},
			},
			"ecommerce_returns.id": {
				Kind: templates.Dimension, Type: "number", Datasets: []string{"ecommerce_refunds"},
				Label: "ID", Description: "Return ID",
			},
			"ecommerce_returns.amount": {
				Kind: templates.Dimension, Type: "number", Datasets: []string{"ecommerce_refunds"},
				Label: "Amount", Description: "Amount refunded", Synonyms: []string{"refund amount"},
			},
		},
		Models: []string{"ecommerce_orders", "ecommerce_returns"},
	}
}

func TestShippedDetectsThePartsFromTheFiles(t *testing.T) {
	got := fixture(t, "ecommerce").Shipped()
	want := templates.Parts{Apps: []string{"mixed.html", "overview.html", "refunds.html", "returns.html"}, Modeling: true, Data: true}
	if !slices.Equal(got.Apps, want.Apps) || got.Modeling != want.Modeling || got.Data != want.Data {
		t.Errorf("Shipped() = %+v, want %+v", got, want)
	}

	appsOnly := templates.Template{Files: map[string][]byte{"anfra-template.json": nil, "apps/catalog.html": nil, "apps/lib/x.html": nil}}
	if got := appsOnly.Shipped(); !slices.Equal(got.Apps, []string{"catalog.html"}) || got.Modeling || got.Data {
		t.Errorf("an apps-only template ships %+v", got)
	}
}

func TestCheckAcceptsThePhaseOneSelections(t *testing.T) {
	shipped := fixture(t, "ecommerce").Shipped()
	for name, p := range map[string]templates.Parts{
		"apps alone":              {Apps: []string{"overview.html"}},
		"apps, modeling and data": {Apps: []string{"overview.html", "refunds.html"}, Modeling: true, Data: true},
		"modeling and data":       {Modeling: true, Data: true},
	} {
		if err := p.Check(shipped); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCheckRefusesAnInvalidOrPhaseTwoSelectionNamingTheRule(t *testing.T) {
	shipped := fixture(t, "ecommerce").Shipped()
	for name, c := range map[string]struct {
		parts templates.Parts
		rule  string
	}{
		"nothing":                {templates.Parts{}, "at least one part"},
		"data alone":             {templates.Parts{Data: true}, "data needs modeling"},
		"apps and data":          {templates.Parts{Apps: []string{"overview.html"}, Data: true}, "data needs modeling"},
		"modeling alone":         {templates.Parts{Modeling: true}, "phase 2"},
		"apps and modeling":      {templates.Parts{Apps: []string{"overview.html"}, Modeling: true}, "phase 2"},
		"an app it doesn't ship": {templates.Parts{Apps: []string{"missing.html"}}, "missing.html"},
	} {
		err := c.parts.Check(shipped)
		if err == nil || !strings.Contains(err.Error(), c.rule) {
			t.Errorf("%s: Check() = %v, want an error naming %q", name, err, c.rule)
		}
	}

	appsOnly := templates.Parts{Apps: []string{"catalog.html"}}
	if err := (templates.Parts{Apps: []string{"catalog.html"}, Modeling: true, Data: true}).Check(appsOnly); err == nil || !strings.Contains(err.Error(), "ships no modeling") {
		t.Errorf("modeling from a template without any: %v", err)
	}
}

func TestCheckAnfraVersionRefusesAnOlderAnfra(t *testing.T) {
	tpl := func(manifest string) templates.Template {
		return templates.Template{ID: "acme/t", Files: map[string][]byte{"anfra-template.json": []byte(manifest)}}
	}
	for name, c := range map[string]struct {
		t       templates.Template
		running string
		refused bool
	}{
		"older":                                {tpl(`{"min_anfra_version": "0.26.0"}`), "0.25.1", true},
		"the same":                             {tpl(`{"min_anfra_version": "0.25.1"}`), "0.25.1", false},
		"a build from source":                  {tpl(`{"min_anfra_version": "0.25.1"}`), "0.25.1+f4fb358.dirty", false},
		"no minimum":                           {tpl(`{"title": "T"}`), "0.1.0", false},
		"no manifest":                          {templates.Template{ID: "acme/t"}, "0.1.0", false},
		"an unknown version":                   {tpl(`{"min_anfra_version": "0.26.0"}`), "", false},
		"a build from source after no release": {tpl(`{"min_anfra_version": "0.26.0"}`), "0.0.0+source", false},
	} {
		err := c.t.CheckAnfraVersion(c.running)
		if refused := err != nil; refused != c.refused || refused && !strings.Contains(err.Error(), "anfra update") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := tpl(`{"min_anfra_version": 1}`).CheckAnfraVersion("0.25.1"); err == nil {
		t.Errorf("a manifest that doesn't read is no error")
	}
}

// The hash is the one `sha256sum anfra-template.json apps/overview.html`, sorted by
// path and piped to sha256sum, gives in base64.
func TestFilesHashIsGosDirectoryHashOfPathsAndContent(t *testing.T) {
	files := map[string][]byte{"anfra-template.json": []byte("{}"), "apps/overview.html": []byte("<!doctype html>")}
	hash, err := templates.Template{Files: files}.FilesHash()
	if err != nil || hash != "h1:OOGgGy8wzIZsAp8Ieii0xyOR2Tvo0N8SofFvVRcadt4=" {
		t.Errorf("FilesHash() = %s, %v", hash, err)
	}
	moved := map[string][]byte{"anfra-template.json": []byte("{}"), "apps/other.html": []byte("<!doctype html>")}
	if other, _ := (templates.Template{Files: moved}).FilesHash(); other == hash {
		t.Error("a file under another name has the same hash")
	}
}
