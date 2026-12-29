package appdeclaration

import "github.com/holistics/anfra/internal/sidecar/anfranode"

// QueryCall is a query a page sends from its app: the query's name, as the call's origin says, and
// what it runs. The name only finds the declared query to compare against; what the call runs is
// what's checked.
type QueryCall struct {
	Query   string
	Dataset string
	AQL     string
	Input   Input
}

// Input is the parts of a call's input that Check reports on: all of it but the page of rows, which
// is never a departure.
type Input struct {
	anfranode.QueryTransforms
	// Timezone and WeekStartDay are empty when the call doesn't say.
	Timezone, WeekStartDay string
	// Seeds is whether the call gives any.
	Seeds bool
}

// DepartureKind is how a QueryCall departs from what its app's declaration makes the page send:
// the part of the call, and what the call does to it.
type DepartureKind string

const (
	// QueryNotDeclared: the app declares no query of the call's name.
	QueryNotDeclared DepartureKind = "query_not_declared"
	// FilterNotDeclared: the app declares no filter of a suggestion call's name, or one that names
	// no field to suggest values of.
	FilterNotDeclared DepartureKind = "filter_not_declared"
	// DatasetDiffers: the call's dataset isn't the declared query's, or a suggestion call's isn't
	// its filter's.
	DatasetDiffers DepartureKind = "dataset_differs"
	// AQLDiffers: the call's AQL isn't the declared query's, or a suggestion call's isn't its
	// filter's (SuggestionAQL), compared exactly.
	AQLDiffers DepartureKind = "aql_differs"
	// AQLConditionAdded: the input adds an AQL condition (conditions), which no control makes. A
	// condition on a field, written as a filter, is checked as a filter.
	AQLConditionAdded DepartureKind = "aql_condition_added"
	// FilterNotMapped: a filter that no filter control mapped into the query makes, as none is
	// mapped to its field with its aggregation, and that picking rows of a query that cross-filters
	// it doesn't make either. Each filter in an or filter is one.
	FilterNotMapped DepartureKind = "filter_not_mapped"
	// DateDrillNotMapped: a date drill whose field matches no mapping from a date drill control into
	// the query. Its grain is free.
	DateDrillNotMapped DepartureKind = "date_drill_not_mapped"
	// TimezoneDiffers: a time zone other than the app's, or one where the app sets none.
	TimezoneDiffers DepartureKind = "timezone_differs"
	// WeekStartDayDiffers: a week start other than the app's, or one where the app sets none.
	WeekStartDayDiffers DepartureKind = "week_start_day_differs"
	// SeedsGiven: the input gives seeds, whatever they hold. A page sends them only to continue a
	// result the server answered with them.
	SeedsGiven DepartureKind = "seeds_given"
)

// Departure is one way a QueryCall departs from what its app's declaration makes the page send.
type Departure struct {
	Kind DepartureKind
	// Field is the field of a FilterNotMapped or DateDrillNotMapped, and Aggregation the filter's.
	Field       string
	Aggregation string
}

// Check lists how c departs from what a makes the page send, in the input's order. None means
// the page's own controls could have made the call. It reports, and decides nothing: the query op
// says which departures it allows. A call to a query a doesn't declare departs in
// that alone, since the rest has nothing to be checked against.
//
// Sorts and pages are never departures: a page sorts by any result column and turns any page. A
// filter control or date drill takes any operator, value or grain, so only the field it's on, and
// a filter's aggregation, are checked.
//
// A filter no control makes may come from picking rows of a query that cross-filters this one. It's
// held to what those rows could say: a field of one of the source query's columns, its values when
// the column shows the field itself, and whole buckets of the grain it shows when it shows dates
// truncated to one. columns says the sources' columns, and is asked only for a source that cross-filters
// this query, when a filter needs it. An error of its ends the check.
func (a App) Check(c QueryCall, columns ColumnsOfQuery) ([]Departure, error) {
	q, ok := a.Queries[c.Query]
	if !ok {
		return []Departure{{Kind: QueryNotDeclared}}, nil
	}
	var out []Departure
	if c.Dataset != q.Dataset {
		out = append(out, Departure{Kind: DatasetDiffers})
	}
	if c.AQL != q.AQL {
		out = append(out, Departure{Kind: AQLDiffers})
	}

	in := c.Input
	weekStartDay := in.WeekStartDay
	if weekStartDay == "" {
		_, weekStartDay = a.Defaults()
	}
	var failed error
	picked := func(f *anfranode.QueryFieldFilter) bool {
		if failed != nil {
			return false
		}
		ok, err := a.picks(c.Query, columns, f, weekStartDay)
		failed = err
		return ok
	}
	out = a.checkInput(out, in,
		func(f *anfranode.QueryFieldFilter) bool {
			return a.maps(FilterEndpoint, c.Query, f.Field, f.Aggregation) || picked(f)
		},
		picked,
		func(field string) bool { return a.maps(DateDrillEndpoint, c.Query, field, "") })
	if failed != nil {
		return nil, failed
	}
	return out, nil
}

// SuggestionCall is the query a page sends for a filter control's suggestions, from its app:
// the filter's name, as the call's origin says, and what it runs.
type SuggestionCall struct {
	Filter  string
	Dataset string
	AQL     string
	Input   Input
}

// SuggestionAQL is the query of a filter's suggestions on field, as the SDK sends it: the field's
// distinct values, as value.
func SuggestionAQL(field string) string {
	return "explore { dimensions { value: " + field + " } }"
}

// CheckSuggestion lists how c departs from the query a makes the page send for a filter's
// suggestions: on the filter's dataset, SuggestionAQL of its field, and at most a contains filter
// on that field with one value, which is what the reader typed. None means the page's own
// filter could have sent it. It reports, and decides nothing, as Check does.
//
// Sorts and pages are never departures, as for a query: they only order and page the field's
// values, which the filter shows the reader anyway.
func (a App) CheckSuggestion(c SuggestionCall) []Departure {
	f, ok := a.Filters[c.Filter]
	if !ok || f.Field == "" {
		return []Departure{{Kind: FilterNotDeclared}}
	}
	var out []Departure
	if c.Dataset != f.Dataset {
		out = append(out, Departure{Kind: DatasetDiffers})
	}
	if c.AQL != SuggestionAQL(f.Field) {
		out = append(out, Departure{Kind: AQLDiffers})
	}
	typed := 0
	return a.checkInput(out, c.Input,
		func(g *anfranode.QueryFieldFilter) bool {
			typed++
			return typed == 1 && g.Field == f.Field && g.Operator == "contains" && len(g.Values) == 1 && g.Aggregation == ""
		},
		func(*anfranode.QueryFieldFilter) bool { return false },
		func(string) bool { return false })
}

// checkInput appends to out how in departs from what the page's controls make: filters on fields
// that allowedFilter takes, or filters whose groups hold only filters that allowedInOr takes, date
// drills on fields that allowedDateDrill takes, and no conditions or seeds; a time zone and week
// start other than a's.
func (a App) checkInput(out []Departure, in Input, allowedFilter, allowedInOr func(*anfranode.QueryFieldFilter) bool, allowedDateDrill func(field string) bool) []Departure {
	if len(in.Conditions) > 0 {
		out = append(out, Departure{Kind: AQLConditionAdded})
	}
	for _, f := range in.Filters {
		switch {
		case f.Or != nil:
			for _, group := range f.Or.Groups {
				for i := range group.Filters {
					if inner := &group.Filters[i]; !allowedInOr(inner) {
						out = append(out, Departure{Kind: FilterNotMapped, Field: inner.Field, Aggregation: inner.Aggregation})
					}
				}
			}
		case f.OnField != nil && !allowedFilter(f.OnField):
			out = append(out, Departure{Kind: FilterNotMapped, Field: f.OnField.Field, Aggregation: f.OnField.Aggregation})
		}
	}
	for _, d := range in.DateDrills {
		if !allowedDateDrill(d.Field) {
			out = append(out, Departure{Kind: DateDrillNotMapped, Field: d.Field})
		}
	}

	timezone, weekStartDay := a.Defaults()
	if in.Timezone != "" && in.Timezone != timezone {
		out = append(out, Departure{Kind: TimezoneDiffers})
	}
	if in.WeekStartDay != "" && in.WeekStartDay != weekStartDay {
		out = append(out, Departure{Kind: WeekStartDayDiffers})
	}
	if in.Seeds {
		out = append(out, Departure{Kind: SeedsGiven})
	}
	return out
}

// maps reports a control mapping from a control of kind from into query, on field with
// aggregation.
func (a App) maps(from EndpointKind, query, field, aggregation string) bool {
	for _, m := range a.Mappings {
		if m.Kind == ControlMapping && m.From.Kind == from && m.To.Kind == QueryEndpoint &&
			m.To.Name == query && m.Field == field && m.Aggregation == aggregation {
			return true
		}
	}
	return false
}
