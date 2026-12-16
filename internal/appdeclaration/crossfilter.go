package appdeclaration

import (
	"strings"
	"time"

	querycmd "github.com/holistics/anfra/internal/command/query"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// CrossFilterColumn is a column of a query that picking its rows can filter other queries by.
type CrossFilterColumn struct {
	// Field is the dataset field it shows, as model.field. Its dataset is its query's.
	Field string `json:"field"`
	// Transform is the function of Field it shows. Nil when it shows the field itself.
	Transform *anfranode.ColumnTransform `json:"transform,omitempty"`
}

// CrossFilterColumns lists each query's columns that can cross-filter others, by the query's name.
type CrossFilterColumns map[string][]CrossFilterColumn

// CrossFilterColumnsOf is which of a compiled query's columns can cross-filter others. A measure
// can't, nor an adhoc column, which no other query has a field for. The SDK leaves both out too.
func CrossFilterColumnsOf(columns []querycmd.QueryResultColumn) []CrossFilterColumn {
	var out []CrossFilterColumn
	for _, c := range columns {
		// Only a measure or an adhoc column has no model.
		if c.IsMeasure || c.Adhoc || c.ModelID == "" {
			continue
		}
		out = append(out, CrossFilterColumn{Field: c.ModelID + "." + c.FieldName, Transform: c.Transform})
	}
	return out
}

// CrossFilterSources is the names of the queries that cross-filter another, each once: the ones
// Check needs the CrossFilterColumns of.
func (a App) CrossFilterSources() []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range a.Mappings {
		if m.Kind == CrossFilterMapping && m.From.Kind == QueryEndpoint && !seen[m.From.Name] {
			seen[m.From.Name] = true
			out = append(out, m.From.Name)
		}
	}
	return out
}

// picks reports whether picking rows of a query that cross-filters query could make f.
// weekStartDay is the day the call's weeks start on, or empty when the call leaves it to the repo.
func (a App) picks(query string, columns CrossFilterColumns, f *anfranode.QueryFieldFilter, weekStartDay string) bool {
	if f.Aggregation != "" || f.Modifier != "" {
		return false
	}
	for _, m := range a.Mappings {
		if m.Kind != CrossFilterMapping || m.To.Kind != QueryEndpoint || m.To.Name != query {
			continue
		}
		drilled := a.maps(DateDrillEndpoint, m.From.Name, f.Field, "")
		for _, c := range columns[m.From.Name] {
			if c.Field == f.Field && c.picks(f, drilled, weekStartDay) {
				return true
			}
		}
	}
	return false
}

// picks reports whether picking values of c could make f, a filter on c's field. drilled says a
// date drill can show c at any grain.
func (c CrossFilterColumn) picks(f *anfranode.QueryFieldFilter, drilled bool, weekStartDay string) bool {
	grain := ""
	if c.Transform != nil {
		if c.Transform.Kind != "date_trunc" {
			return false
		}
		grain = c.Transform.Grain
	}
	switch f.Operator {
	case "is_null":
		return len(f.Values) == 0
	case "is":
		return c.Transform == nil && len(f.Values) > 0
	case "matches":
		if len(f.Values) != 1 {
			return false
		}
		text, ok := f.Values[0].(string)
		if !ok {
			return false
		}
		if drilled {
			// Every grain's buckets start on a whole minute, the finest grain.
			grain = "minute"
		}
		return wholeBuckets(text, grain, weekStartDay)
	}
	return false
}

// wholeBuckets reports whether text is a range as the SDK writes one for picked dates, "start until
// end", that starts and ends where buckets of grain do. With no weekStartDay, weeks may start on
// any day, as long as the range is whole weeks.
func wholeBuckets(text, grain, weekStartDay string) bool {
	from, to, ok := strings.Cut(text, " until ")
	if !ok {
		return false
	}
	start, ok := parseBucket(from)
	if !ok {
		return false
	}
	end, ok := parseBucket(to)
	if !ok || !start.Before(end) {
		return false
	}
	if grain == "week" && weekStartDay == "" {
		return startsDay(start) && startsDay(end) && int(end.Sub(start).Hours())%(7*24) == 0
	}
	return startsBucket(start, grain, weekStartDay) && startsBucket(end, grain, weekStartDay)
}

// parseBucket reads a bucket's start as the SDK writes it: a date, or a date and time. The time is
// the wall clock's in the call's time zone, which the check needs no zone for.
func parseBucket(s string) (time.Time, bool) {
	for _, layout := range []string{time.DateOnly, time.DateTime} {
		// Format back, since Parse also takes fractional seconds, which the SDK never writes.
		if t, err := time.Parse(layout, s); err == nil && t.Format(layout) == s {
			return t, true
		}
	}
	return time.Time{}, false
}

func startsDay(t time.Time) bool { return t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 }

// startsBucket reports whether a bucket of grain starts at t. None does for a grain it doesn't
// know.
func startsBucket(t time.Time, grain, weekStartDay string) bool {
	switch grain {
	case "minute":
		return t.Second() == 0
	case "hour":
		return t.Minute() == 0 && t.Second() == 0
	case "day":
		return startsDay(t)
	case "week":
		return startsDay(t) && strings.EqualFold(t.Weekday().String(), weekStartDay)
	case "month":
		return startsDay(t) && t.Day() == 1
	case "quarter":
		return startsDay(t) && t.Day() == 1 && (t.Month()-1)%3 == 0
	case "year":
		return startsDay(t) && t.Day() == 1 && t.Month() == time.January
	}
	return false
}
