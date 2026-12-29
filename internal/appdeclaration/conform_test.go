package appdeclaration_test

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/appdeclaration"
	querycmd "github.com/holistics/anfra/internal/command/query"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/jsonkit"
)

// conformance is what the SDK's own test records of a page using one control of each kind
// (web/sdk/src/app/execution/conformance.test.ts): the app's declaration, the calls it made, and
// the calls its backend sent for a filter's suggestions.
type conformance struct {
	App   appdeclaration.App `json:"app"`
	Calls []struct {
		Query   string              `json:"query"`
		Dataset string              `json:"dataset"`
		AQL     string              `json:"aql"`
		Input   querycmd.QueryInput `json:"input"`
	} `json:"calls"`
	Suggestions []struct {
		Filter  string              `json:"filter"`
		Dataset string              `json:"dataset"`
		AQL     string              `json:"aql"`
		Input   querycmd.QueryInput `json:"input"`
	} `json:"suggestions"`
	// Picks is another app's calls to its query target, as rows of its queries source and drilled
	// are picked, and those two queries' columns.
	Picks struct {
		App     appdeclaration.App                   `json:"app"`
		Columns map[string][]anfranode.ExploreColumn `json:"columns"`
		Calls   []struct {
			Query   string              `json:"query"`
			Dataset string              `json:"dataset"`
			AQL     string              `json:"aql"`
			Input   querycmd.QueryInput `json:"input"`
		} `json:"calls"`
	} `json:"picks"`
	// Declared is a page that writes its app out, and the calls it made through Anfra.loadApp().
	Declared struct {
		Definition string                               `json:"definition"`
		Columns    map[string][]anfranode.ExploreColumn `json:"columns"`
		Calls      []struct {
			Query   string              `json:"query"`
			Dataset string              `json:"dataset"`
			AQL     string              `json:"aql"`
			Input   querycmd.QueryInput `json:"input"`
		} `json:"calls"`
	} `json:"declared"`
}

// crossFilterColumns is the columns of the picks' source queries.
func (c conformance) crossFilterColumns() appdeclaration.ColumnsOfQuery {
	return columnsOf(c.Picks.Columns)
}

func columnsOf(compiled map[string][]anfranode.ExploreColumn) appdeclaration.ColumnsOfQuery {
	return func(name string) ([]appdeclaration.CrossFilterColumn, error) {
		var out []appdeclaration.CrossFilterColumn
		for _, c := range compiled[name] {
			if column, ok := appdeclaration.CrossFilterColumnOf(c); ok {
				out = append(out, column)
			}
		}
		return out, nil
	}
}

// inputOf is what's checked of a call's input.
func inputOf(in querycmd.QueryInput) appdeclaration.Input {
	return appdeclaration.Input{QueryTransforms: in.QueryTransforms, Timezone: in.Timezone, WeekStartDay: in.WeekStartDay, Seeds: in.Seeds != nil && *in.Seeds != (querycmd.Seeds{})}
}

// check is a's Check, whose columns never fail here.
func check(t *testing.T, a appdeclaration.App, c appdeclaration.QueryCall, columns appdeclaration.ColumnsOfQuery) []appdeclaration.Departure {
	t.Helper()
	if columns == nil {
		columns = columnsOf(nil)
	}
	got, err := a.Check(c, columns)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func recorded(t *testing.T) conformance {
	t.Helper()
	b, err := os.ReadFile("testdata/conformance.json")
	if err != nil {
		t.Fatal(err)
	}
	var c conformance
	if err := jsonkit.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Calls) == 0 {
		t.Fatal("the fixture records no call")
	}
	return c
}

// What the SDK sends from a page's controls departs in nothing from what the page's declaration
// makes it send, so the check refuses no call the page makes itself.
func TestCallsThePageMakesConform(t *testing.T) {
	c := recorded(t)
	for i, call := range c.Calls {
		got := check(t, c.App, appdeclaration.QueryCall{Query: call.Query, Dataset: call.Dataset, AQL: call.AQL, Input: inputOf(call.Input)}, nil)
		if len(got) != 0 {
			t.Errorf("call %d departs: %+v", i, got)
		}
	}
}

// The app read from a page's text takes every call the page makes: each control's, a new page size's
// and a cross-filter's. A call the text declares nothing for still departs.
func TestCallsConformToTheAppReadFromThePagesText(t *testing.T) {
	c := recorded(t).Declared
	app, issues := appdeclaration.ReadText([]byte(c.Definition))
	if app == nil {
		t.Fatalf("reading the text: %v", issues)
	}
	columns := columnsOf(c.Columns)
	if len(c.Calls) < 5 {
		t.Fatalf("the fixture records %d calls", len(c.Calls))
	}
	for i, call := range c.Calls {
		if got := check(t, *app, appdeclaration.QueryCall{Query: call.Query, Dataset: call.Dataset, AQL: call.AQL, Input: inputOf(call.Input)}, columns); len(got) != 0 {
			t.Errorf("call %d departs: %+v", i, got)
		}
	}
	picked := c.Calls[len(c.Calls)-1]
	if got := check(t, *app, appdeclaration.QueryCall{Query: picked.Query, Dataset: picked.Dataset, AQL: picked.AQL, Input: inputOf(picked.Input)}, nil); len(got) != 1 || got[0].Kind != appdeclaration.FilterNotMapped {
		t.Errorf("rows picked in a query whose columns the host lacks: %+v, want a departure", got)
	}
}

// Each change a page's controls can't make is a departure, named by its kind and, for a filter or
// date drill, the field.
func TestCheckListsEachDeparture(t *testing.T) {
	c := recorded(t)
	base := c.Calls[len(c.Calls)-1]
	call := func(edit func(*appdeclaration.QueryCall)) appdeclaration.QueryCall {
		in := inputOf(base.Input)
		in.Filters = slices.Clone(in.Filters)
		in.DateDrills = slices.Clone(in.DateDrills)
		out := appdeclaration.QueryCall{Query: base.Query, Dataset: base.Dataset, AQL: base.AQL, Input: in}
		edit(&out)
		return out
	}
	field := func(f, aggregation string) anfranode.QueryFilter {
		return anfranode.QueryFilter{OnField: &anfranode.QueryFieldFilter{Field: f, Operator: "is", Values: []any{"x"}, Aggregation: aggregation}}
	}

	for _, tc := range []struct {
		name string
		edit func(*appdeclaration.QueryCall)
		want []appdeclaration.Departure
	}{
		{"a query the app doesn't declare", func(c *appdeclaration.QueryCall) { c.Query = "salaries" },
			[]appdeclaration.Departure{{Kind: appdeclaration.QueryNotDeclared}}},
		{"another dataset", func(c *appdeclaration.QueryCall) { c.Dataset = "hr" },
			[]appdeclaration.Departure{{Kind: appdeclaration.DatasetDiffers}}},
		{"other AQL", func(c *appdeclaration.QueryCall) { c.AQL += " " },
			[]appdeclaration.Departure{{Kind: appdeclaration.AQLDiffers}}},
		{"a condition", func(c *appdeclaration.QueryCall) {
			c.Input.Conditions = []anfranode.QueryCondition{{Expr: "users.salary > 100000"}}
		}, []appdeclaration.Departure{{Kind: appdeclaration.AQLConditionAdded}}},
		{"a filter on a field no control maps", func(c *appdeclaration.QueryCall) {
			c.Input.Filters = append(c.Input.Filters, field("users.salary", ""))
		}, []appdeclaration.Departure{{Kind: appdeclaration.FilterNotMapped, Field: "users.salary"}}},
		{"a mapped field with another aggregation", func(c *appdeclaration.QueryCall) {
			c.Input.Filters = append(c.Input.Filters, field("orders.id", "sum"))
		}, []appdeclaration.Departure{{Kind: appdeclaration.FilterNotMapped, Field: "orders.id", Aggregation: "sum"}}},
		{"a filter on the date drill's field", func(c *appdeclaration.QueryCall) {
			c.Input.Filters = []anfranode.QueryFilter{field("orders.created_at", "")}
			c.Input.DateDrills = nil
		}, nil},
		{"a date drill on a field only a filter maps", func(c *appdeclaration.QueryCall) {
			c.Input.DateDrills = append(c.Input.DateDrills, anfranode.QueryDateDrill{Field: "users.region", Grain: "day"})
		}, []appdeclaration.Departure{{Kind: appdeclaration.DateDrillNotMapped, Field: "users.region"}}},
		{"an or filter", func(c *appdeclaration.QueryCall) {
			c.Input.Filters = append(c.Input.Filters, anfranode.QueryFilter{Or: &anfranode.QueryOrFilter{Groups: []anfranode.QueryFilterGroup{
				{Filters: []anfranode.QueryFieldFilter{{Field: "users.region", Operator: "is", Values: []any{"APAC"}}}},
			}}})
		}, []appdeclaration.Departure{{Kind: appdeclaration.FilterNotMapped, Field: "users.region"}}},
		{"another time zone and week start", func(c *appdeclaration.QueryCall) {
			c.Input.Timezone, c.Input.WeekStartDay = "UTC", "monday"
		}, []appdeclaration.Departure{{Kind: appdeclaration.TimezoneDiffers}, {Kind: appdeclaration.WeekStartDayDiffers}}},
		{"seeds", func(c *appdeclaration.QueryCall) { c.Input.Seeds = true }, []appdeclaration.Departure{{Kind: appdeclaration.SeedsGiven}}},
		{"another sort", func(c *appdeclaration.QueryCall) {
			c.Input.Sorts = []anfranode.QuerySort{{Field: "region", Direction: "asc"}}
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := check(t, c.App, call(tc.edit), nil); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("departures = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// The time zone and week start an app's queries send are its query.default.input's, else its own.
func TestDefaultsPreferTheQueriesDefaultInput(t *testing.T) {
	var a appdeclaration.App
	if err := jsonkit.Unmarshal([]byte(`{"timezone": "UTC", "weekStartDay": "monday",
		"query": {"default": {"input": {"timezone": "Asia/Singapore"}}}, "queries": {}}`), &a); err != nil {
		t.Fatal(err)
	}
	if tz, week := a.Defaults(); tz != "Asia/Singapore" || week != "monday" {
		t.Errorf("Defaults() = %q, %q", tz, week)
	}
}

// Check reads every part of a call's input that can change what the query returns. A part added
// to the Query Input, a filter, a date drill or the seeds fails here until it is listed with what
// Check does with it, so a new part is never let through by a check that doesn't know it.
func TestCheckNamesEveryPartOfTheInput(t *testing.T) {
	decided := map[string][]string{
		// sorts, pagination: never a departure. The rest: checked.
		"QueryInput":       {"filters", "conditions", "sorts", "dateDrills", "pagination", "timezone", "weekStartDay", "seeds"},
		"QueryFieldFilter": {"field", "operator", "values", "modifier", "aggregation"}, // a control's: field and aggregation checked, the rest free. A pick's: all checked
		"QueryOrFilter":    {"or"},                                                     // each filter in its groups checked as a pick's
		"QueryFilterGroup": {"filters"},
		"QueryDateDrill":   {"field", "grain"}, // field checked; grain free
		"Seeds":            {"referenceTime"},  // any seed is a departure
	}
	for _, typ := range []reflect.Type{
		reflect.TypeFor[querycmd.QueryInput](),
		reflect.TypeFor[anfranode.QueryFieldFilter](),
		reflect.TypeFor[anfranode.QueryOrFilter](),
		reflect.TypeFor[anfranode.QueryFilterGroup](),
		reflect.TypeFor[anfranode.QueryDateDrill](),
		reflect.TypeFor[querycmd.Seeds](),
	} {
		got := jsonNames(typ)
		if want := decided[typ.Name()]; !slices.Equal(got, want) {
			t.Errorf("%s has %v; Check decides %v", typ.Name(), got, want)
		}
	}
	// A filter is either kind, and nothing else.
	if n := reflect.TypeFor[anfranode.QueryFilter]().NumField(); n != 2 {
		t.Errorf("QueryFilter has %d kinds; Check decides 2", n)
	}
}

// jsonNames is typ's JSON member names, in order, with an embedded struct's in its place.
func jsonNames(typ reflect.Type) []string {
	var out []string
	for f := range typ.Fields() {
		if f.Anonymous {
			out = append(out, jsonNames(f.Type)...)
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		out = append(out, name)
	}
	return out
}

// What the SDK sends for a filter's suggestions departs in nothing from what the page's
// declaration makes it send, typed search included.
func TestSuggestionsThePageAsksForConform(t *testing.T) {
	c := recorded(t)
	if len(c.Suggestions) < 2 {
		t.Fatal("the fixture records no suggestion with a search and one without")
	}
	for i, s := range c.Suggestions {
		got := c.App.CheckSuggestion(appdeclaration.SuggestionCall{Filter: s.Filter, Dataset: s.Dataset, AQL: s.AQL, Input: inputOf(s.Input)})
		if len(got) != 0 {
			t.Errorf("suggestion %d departs: %+v", i, got)
		}
	}
}

// A suggestion call departs in anything but the filter's field, searched at most once with
// contains: another filter, field or dataset, another filter or operator, and what a query's
// input departs in besides.
func TestCheckSuggestionListsEachDeparture(t *testing.T) {
	c := recorded(t)
	base := c.Suggestions[len(c.Suggestions)-1]
	call := func(edit func(*appdeclaration.SuggestionCall)) appdeclaration.SuggestionCall {
		in := inputOf(base.Input)
		in.Filters = slices.Clone(in.Filters)
		out := appdeclaration.SuggestionCall{Filter: base.Filter, Dataset: base.Dataset, AQL: base.AQL, Input: in}
		edit(&out)
		return out
	}
	on := func(field, operator string, values ...any) anfranode.QueryFilter {
		return anfranode.QueryFilter{OnField: &anfranode.QueryFieldFilter{Field: field, Operator: operator, Values: values}}
	}
	for name, tc := range map[string]struct {
		call appdeclaration.SuggestionCall
		want []appdeclaration.Departure
	}{
		"a filter the app doesn't declare": {call(func(c *appdeclaration.SuggestionCall) { c.Filter = "nope" }),
			[]appdeclaration.Departure{{Kind: appdeclaration.FilterNotDeclared}}},
		"a filter with no field": {call(func(c *appdeclaration.SuggestionCall) { c.Filter = "dates" }),
			[]appdeclaration.Departure{{Kind: appdeclaration.FilterNotDeclared}}},
		"another dataset": {call(func(c *appdeclaration.SuggestionCall) { c.Dataset = "hr" }),
			[]appdeclaration.Departure{{Kind: appdeclaration.DatasetDiffers}}},
		"another field's values": {call(func(c *appdeclaration.SuggestionCall) { c.AQL = appdeclaration.SuggestionAQL("users.salary") }),
			[]appdeclaration.Departure{{Kind: appdeclaration.AQLDiffers}}},
		"a search on another field": {call(func(c *appdeclaration.SuggestionCall) {
			c.Input.Filters = []anfranode.QueryFilter{on("users.salary", "contains", "1")}
		}),
			[]appdeclaration.Departure{{Kind: appdeclaration.FilterNotMapped, Field: "users.salary"}}},
		"another operator": {call(func(c *appdeclaration.SuggestionCall) {
			c.Input.Filters = []anfranode.QueryFilter{on("users.region", "is", "APAC")}
		}),
			[]appdeclaration.Departure{{Kind: appdeclaration.FilterNotMapped, Field: "users.region"}}},
		"two searches": {call(func(c *appdeclaration.SuggestionCall) {
			c.Input.Filters = []anfranode.QueryFilter{on("users.region", "contains", "a"), on("users.region", "contains", "p")}
		}), []appdeclaration.Departure{{Kind: appdeclaration.FilterNotMapped, Field: "users.region"}}},
		"a date drill": {call(func(c *appdeclaration.SuggestionCall) {
			c.Input.DateDrills = []anfranode.QueryDateDrill{{Field: "orders.created_at", Grain: "month"}}
		}), []appdeclaration.Departure{{Kind: appdeclaration.DateDrillNotMapped, Field: "orders.created_at"}}},
	} {
		if got := c.App.CheckSuggestion(tc.call); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
	}
}
