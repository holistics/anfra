package templates_test

import (
	"context"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/sidecar/anfranode/anfranodetest"
	"github.com/holistics/anfra/shared/templates"
)

// The mapping of the ecommerce fixture's overview app onto a repo with one
// dataset, sales: both template datasets map onto it.
var overviewMapping = templates.Mapping{
	Datasets: map[string]string{"ecommerce": "sales", "ecommerce_refunds": "sales"},
	Fields: map[string]string{
		"ecommerce_orders.status":     "orders.status",
		"ecommerce_orders.created_at": "orders.placed_at",
		"ecommerce_orders.total":      "orders.amount",
		"revenue":                     "net_revenue",
		"total_orders":                "orders_count",
		"aov":                         "net_revenue / orders_count",
		"ecommerce_returns.reason":    "returns.cause",
		"ecommerce_returns.id":        "returns.id",
	},
	Values: map[string]map[string]string{
		"ecommerce_orders.status":  {"completed": "delivered"},
		"ecommerce_returns.reason": {"late": "overdue"},
	},
}

// repo is a user's repo's datasets: by dataset, the kind and type of each
// target that reads in it. It records what it was asked.
type repo struct {
	fields map[string]map[string]templates.Field
	asked  []string
}

func (r *repo) Field(_ context.Context, dataset, expr string) (templates.Field, error) {
	r.asked = append(r.asked, dataset+": "+expr)
	f, ok := r.fields[dataset][expr]
	if !ok {
		return templates.Field{}, fmt.Errorf("%s is not defined", expr)
	}
	return f, nil
}

func salesRepo() *repo {
	text := templates.Field{Kind: templates.Dimension, Type: "text"}
	number := templates.Field{Kind: templates.Dimension, Type: "number"}
	metric := templates.Field{Kind: templates.Metric, Type: "number"}
	return &repo{fields: map[string]map[string]templates.Field{"sales": {
		"orders.status":              text,
		"orders.placed_at":           {Kind: templates.Dimension, Type: "datetime"},
		"orders.amount":              number,
		"net_revenue":                metric,
		"orders_count":               metric,
		"net_revenue / orders_count": metric,
		"returns.cause":              text,
		"returns.id":                 number,
	}}}
}

func mapper(t *testing.T, r *repo) templates.Mapper {
	return templates.Mapper{Parser: anfranodetest.Start(t), Datasets: r}
}

func applyOverview(t *testing.T, m templates.Mapper, mapping templates.Mapping) (templates.Changeset, error) {
	t.Helper()
	return m.Apply(context.Background(), fixture(t, "ecommerce"), templates.Parts{Apps: []string{"overview.html"}}, mapping, target)
}

func TestApplyMapsAppsInstalledAlone(t *testing.T) {
	r := salesRepo()
	cs, err := applyOverview(t, mapper(t, r), overviewMapping)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/mapped/overview.html")
	if err != nil {
		t.Fatal(err)
	}
	if got := cs.Files[target.Folder+"/overview.html"]; string(got) != string(want) {
		t.Errorf("mapped overview.html:\n%s\nwant:\n%s", got, want)
	}
	if len(cs.Files) != 1 || len(cs.DataSources) != 0 {
		t.Errorf("apps alone wrote %d files and %d data sources", len(cs.Files), len(cs.DataSources))
	}
	if in := cs.Install; in.Parts.Modeling || in.Parts.Data || in.Mapping.Fields["aov"] != "net_revenue / orders_count" {
		t.Errorf("install = %+v", in)
	}
	// Each target is checked once in sales, though two template datasets map onto it.
	slices.Sort(r.asked)
	if len(r.asked) != len(overviewMapping.Fields) || len(slices.Compact(slices.Clone(r.asked))) != len(r.asked) {
		t.Errorf("checked %v", r.asked)
	}
}

func TestApplyGivesTheSameBytesEachRun(t *testing.T) {
	m := mapper(t, salesRepo())
	first, err := applyOverview(t, m, overviewMapping)
	if err != nil {
		t.Fatal(err)
	}
	second, err := applyOverview(t, m, overviewMapping)
	if err != nil {
		t.Fatal(err)
	}
	for p, content := range first.Files {
		if string(second.Files[p]) != string(content) {
			t.Errorf("%s differs between runs", p)
		}
	}
	a := templates.Record{Installs: map[string]templates.Install{target.Name: first.Install}}
	b := templates.Record{Installs: map[string]templates.Install{target.Name: second.Install}}
	if string(a.Format()) != string(b.Format()) {
		t.Errorf("the record entry differs between runs:\n%s\n%s", a.Format(), b.Format())
	}
}

func TestApplyFailsOnATargetThatDoesNotValidateInAMappedDataset(t *testing.T) {
	r := salesRepo()
	r.fields["refunds"] = map[string]templates.Field{"returns.id": {Kind: templates.Dimension, Type: "number"}}
	mapping := overviewMapping
	mapping.Datasets = map[string]string{"ecommerce": "sales", "ecommerce_refunds": "refunds"}

	_, err := applyOverview(t, mapper(t, r), mapping)
	if err == nil || !strings.Contains(err.Error(), "ecommerce_returns.reason") || !strings.Contains(err.Error(), "refunds") {
		t.Fatalf("Apply() = %v, want it to name the field ecommerce_returns.reason and the dataset refunds", err)
	}
}

func TestApplyFailsOnATargetOfAnotherKindOrType(t *testing.T) {
	r := salesRepo()
	r.fields["sales"]["orders.status"] = templates.Field{Kind: templates.Dimension, Type: "number"}

	_, err := applyOverview(t, mapper(t, r), overviewMapping)
	if err == nil || !strings.Contains(err.Error(), "ecommerce_orders.status") || !strings.Contains(err.Error(), "number") {
		t.Fatalf("Apply() = %v, want it to name the field and the type", err)
	}
}

func TestApplyFailsOnAFieldWithNoTarget(t *testing.T) {
	mapping := overviewMapping
	mapping.Fields = map[string]string{"revenue": "net_revenue"}

	_, err := applyOverview(t, mapper(t, salesRepo()), mapping)
	if err == nil || !strings.Contains(err.Error(), "ecommerce_orders.created_at") {
		t.Fatalf("Apply() = %v, want it to name an unmapped field", err)
	}
}

func TestApplyFailsOnARewrittenFragmentThatNoLongerReads(t *testing.T) {
	r := salesRepo()
	r.fields["sales"]["net_revenue)"] = templates.Field{Kind: templates.Metric, Type: "number"}
	mapping := overviewMapping
	mapping.Fields = map[string]string{}
	for k, v := range overviewMapping.Fields {
		mapping.Fields[k] = v
	}
	mapping.Fields["revenue"] = "net_revenue)"

	_, err := applyOverview(t, mapper(t, r), mapping)
	if err == nil || !strings.Contains(err.Error(), "overview.html") || !strings.Contains(err.Error(), "line 17") {
		t.Fatalf("Apply() = %v, want it to name the app and line 17", err)
	}
}

// The record keeps what the apps were mapped onto, not what else the mapping
// said: an entry for an app left out, or for nothing at all.
func TestApplyRecordsOnlyTheMappingTheAppsUse(t *testing.T) {
	mapping := templates.Mapping{
		Datasets: maps.Clone(overviewMapping.Datasets),
		Fields:   maps.Clone(overviewMapping.Fields),
		Values:   maps.Clone(overviewMapping.Values),
	}
	mapping.Datasets["other"] = "sales"
	mapping.Fields["ecommerce_returns.amount"] = "returns.amount"
	mapping.Values["ecommerce_returns.amount"] = map[string]string{"1": "2"}
	mapping.Values["ecommerce_orders.status"] = map[string]string{"completed": "delivered", "pending": "open"}

	cs, err := applyOverview(t, mapper(t, salesRepo()), mapping)
	if err != nil {
		t.Fatal(err)
	}
	if got := cs.Install.Mapping; !reflect.DeepEqual(got, overviewMapping) {
		t.Errorf("recorded %+v, want %+v", got, overviewMapping)
	}
}
