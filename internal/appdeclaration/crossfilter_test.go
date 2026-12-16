package appdeclaration_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// What the SDK sends as a reader picks rows departs in nothing, given the source queries' columns.
// Without them, every pick departs.
func TestPicksThePageMakesConform(t *testing.T) {
	c := recorded(t)
	if len(c.Picks.Calls) < 2 {
		t.Fatal("the fixture records no pick")
	}
	if got, want := c.Picks.App.CrossFilterSources(), []string{"source", "drilled"}; !slices.Equal(got, want) {
		t.Errorf("CrossFilterSources = %v, want %v", got, want)
	}
	for i, call := range c.Picks.Calls {
		q := appdeclaration.QueryCall{Query: call.Query, Dataset: call.Dataset, AQL: call.AQL, Input: call.Input}
		if got := c.Picks.App.Check(q, c.crossFilterColumns()); len(got) != 0 {
			t.Errorf("call %d departs: %+v", i, got)
		}
		if got := c.Picks.App.Check(q, nil); len(call.Input.Filters) > 0 && len(got) == 0 {
			t.Errorf("call %d departs in nothing without the sources' columns", i)
		}
	}
}

// A filter no control makes is allowed only when picking rows of a cross-filter's source makes it.
func TestCheckHoldsAPickToWhatTheSourceShows(t *testing.T) {
	const created = "orders.created_at"
	month := &anfranode.ColumnTransform{Kind: "date_trunc", Grain: "month"}
	week := &anfranode.ColumnTransform{Kind: "date_trunc", Grain: "week"}
	edge := func(from, to string) appdeclaration.Mapping {
		return appdeclaration.Mapping{
			Kind: appdeclaration.CrossFilterMapping,
			From: appdeclaration.Endpoint{Kind: appdeclaration.QueryEndpoint, Name: from},
			To:   appdeclaration.Endpoint{Kind: appdeclaration.QueryEndpoint, Name: to},
		}
	}
	drill := appdeclaration.Mapping{
		Kind: appdeclaration.ControlMapping, Field: created,
		From: appdeclaration.Endpoint{Kind: appdeclaration.DateDrillEndpoint, Name: "grain"},
		To:   appdeclaration.Endpoint{Kind: appdeclaration.QueryEndpoint, Name: "source"},
	}
	on := func(field, operator string, values ...any) anfranode.QueryFieldFilter {
		return anfranode.QueryFieldFilter{Field: field, Operator: operator, Values: values}
	}
	region := appdeclaration.CrossFilterColumn{Field: "users.region"}

	for name, tc := range map[string]struct {
		column  appdeclaration.CrossFilterColumn
		filter  anfranode.QueryFieldFilter
		drilled bool
		week    string
		query   string
		want    bool
	}{
		"values of a field":                  {column: region, filter: on("users.region", "is", "APAC"), want: true},
		"no value of a field":                {column: region, filter: on("users.region", "is_null"), want: true},
		"another field":                      {column: region, filter: on("users.salary", "is", "1")},
		"another operator":                   {column: region, filter: on("users.region", "contains", "A")},
		"a range of a field with no grain":   {column: region, filter: on("users.region", "matches", "2026-01-01 until 2026-02-01")},
		"a modifier":                         {column: region, filter: anfranode.QueryFieldFilter{Field: "users.region", Operator: "is", Values: []any{"1"}, Modifier: "day"}},
		"an aggregation":                     {column: region, filter: anfranode.QueryFieldFilter{Field: "users.region", Operator: "is", Values: []any{"1"}, Aggregation: "count"}},
		"a query the source doesn't filter":  {column: region, filter: on("users.region", "is", "APAC"), query: "other"},
		"the source itself":                  {column: region, filter: on("users.region", "is", "APAC"), query: "source"},
		"whole months":                       {column: appdeclaration.CrossFilterColumn{Field: created, Transform: month}, filter: on(created, "matches", "2026-01-01 until 2026-03-01"), want: true},
		"whole months, with a time":          {column: appdeclaration.CrossFilterColumn{Field: created, Transform: month}, filter: on(created, "matches", "2026-01-01 00:00:00 until 2026-02-01 00:00:00"), want: true},
		"a day of a month":                   {column: appdeclaration.CrossFilterColumn{Field: created, Transform: month}, filter: on(created, "matches", "2026-01-05 until 2026-01-06")},
		"a month to its middle":              {column: appdeclaration.CrossFilterColumn{Field: created, Transform: month}, filter: on(created, "matches", "2026-01-01 until 2026-01-15")},
		"an instant of a month":              {column: appdeclaration.CrossFilterColumn{Field: created, Transform: month}, filter: on(created, "is", "2026-01-01")},
		"months backwards":                   {column: appdeclaration.CrossFilterColumn{Field: created, Transform: month}, filter: on(created, "matches", "2026-03-01 until 2026-01-01")},
		"another date phrase":                {column: appdeclaration.CrossFilterColumn{Field: created, Transform: month}, filter: on(created, "matches", "last 3 days")},
		"fractional seconds":                 {column: appdeclaration.CrossFilterColumn{Field: created, Transform: month}, filter: on(created, "matches", "2026-01-01 00:00:00.5 until 2026-02-01")},
		"a day of a month with a date drill": {column: appdeclaration.CrossFilterColumn{Field: created, Transform: month}, filter: on(created, "matches", "2026-01-05 until 2026-01-06"), drilled: true, want: true},
		"seconds with a date drill":          {column: appdeclaration.CrossFilterColumn{Field: created, Transform: month}, filter: on(created, "matches", "2026-01-05 00:00:01 until 2026-01-05 00:00:02"), drilled: true},
		"weeks from their first day":         {column: appdeclaration.CrossFilterColumn{Field: created, Transform: week}, filter: on(created, "matches", "2026-01-04 until 2026-01-11"), week: "sunday", want: true},
		"weeks from another day":             {column: appdeclaration.CrossFilterColumn{Field: created, Transform: week}, filter: on(created, "matches", "2026-01-05 until 2026-01-12"), week: "sunday"},
		"weeks from the repo's first day":    {column: appdeclaration.CrossFilterColumn{Field: created, Transform: week}, filter: on(created, "matches", "2026-01-05 until 2026-01-12"), want: true},
		"part of a week from the repo's":     {column: appdeclaration.CrossFilterColumn{Field: created, Transform: week}, filter: on(created, "matches", "2026-01-05 until 2026-01-08")},
		"a function it doesn't know": {column: appdeclaration.CrossFilterColumn{Field: created, Transform: &anfranode.ColumnTransform{Kind: "date_part"}},
			filter: on(created, "is", "1")},
		"a function it doesn't know, drilled": {column: appdeclaration.CrossFilterColumn{Field: created, Transform: &anfranode.ColumnTransform{Kind: "date_part"}},
			filter: on(created, "matches", "2026-01-01 until 2026-02-01"), drilled: true},
	} {
		t.Run(name, func(t *testing.T) {
			q := appdeclaration.Query{Dataset: "sales", AQL: "explore {}"}
			a := appdeclaration.App{
				WeekStartDay: tc.week,
				Queries:      map[string]appdeclaration.Query{"source": q, "target": q, "other": q},
				Mappings:     []appdeclaration.Mapping{edge("source", "target")},
			}
			if tc.drilled {
				a.Mappings = append(a.Mappings, drill)
			}
			query := tc.query
			if query == "" {
				query = "target"
			}
			var want []appdeclaration.Departure
			if !tc.want {
				want = []appdeclaration.Departure{{Kind: appdeclaration.FilterNotMapped, Field: tc.filter.Field, Aggregation: tc.filter.Aggregation}}
			}
			columns := appdeclaration.CrossFilterColumns{"source": {tc.column}}
			// On its own, and in a group of an or filter.
			for _, f := range []anfranode.QueryFilter{
				{OnField: &tc.filter},
				{Or: &anfranode.QueryOrFilter{Groups: []anfranode.QueryFilterGroup{{Filters: []anfranode.QueryFieldFilter{tc.filter}}}}},
			} {
				call := appdeclaration.QueryCall{Query: query, Dataset: q.Dataset, AQL: q.AQL}
				call.Input.Filters = []anfranode.QueryFilter{f}
				if got := a.Check(call, columns); !reflect.DeepEqual(got, want) {
					t.Errorf("departures = %+v, want %+v", got, want)
				}
			}
		})
	}
}
