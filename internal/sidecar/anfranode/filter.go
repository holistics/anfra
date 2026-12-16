package anfranode

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holistics/anfra/shared/jsonkit"
)

// QueryFilter is one of the Query Input's filters: a condition on a field, or
// an or of groups of them. Exactly one of its fields is set.
type QueryFilter struct {
	OnField *QueryFieldFilter
	Or      *QueryOrFilter
}

// QueryFieldFilter is a condition on a field.
type QueryFieldFilter struct {
	Field       string `json:"field" doc:"model.field for a dataset field, or the name of a dataset metric"`
	Operator    string `json:"operator" doc:"the operator, such as is, contains, between, last"`
	Values      []any  `json:"values" doc:"the operator's values, empty for an operator that takes none. Write a number as a string, such as \"9007199254740993\", because a JSON number may have lost digits and is refused. Write a date or text as a string too, and a truefalse value as true or false."`
	Modifier    string `json:"modifier,omitempty" doc:"the date unit of a relative operator, such as day"`
	Aggregation string `json:"aggregation,omitempty" doc:"the aggregation to apply to the field before filtering, such as sum"`
}

// QueryOrFilter is a filter that a row matches when it matches any of its
// groups. It says what filters ANDed together can't, such as the rows a reader
// picked on a chart.
type QueryOrFilter struct {
	Groups []QueryFilterGroup `json:"or" minItems:"1" doc:"the groups: a row matches when it matches any group, and a group when it matches each of its filters"`
}

// QueryFilterGroup is one group of an or filter: filters on fields, ANDed.
type QueryFilterGroup struct {
	Filters []QueryFieldFilter `json:"filters" minItems:"1" doc:"filters on fields, ANDed. A filter on an aggregate or a metric is refused, because it applies after aggregating."`
}

// MarshalJSONTo encodes the filter set, within the encoder it is in, so the
// encoder's options reach inside it.
func (f QueryFilter) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch {
	case f.OnField != nil:
		return jsonkit.MarshalEncode(enc, f.OnField)
	case f.Or != nil:
		return jsonkit.MarshalEncode(enc, f.Or)
	}
	return fmt.Errorf("anfranode: a QueryFilter with nothing set")
}

// UnmarshalJSON decodes an or filter when it has the key or, and a filter on a
// field otherwise. An or filter takes no other key, so one with another is
// refused rather than read without it.
func (f *QueryFilter) UnmarshalJSON(b []byte) error {
	var keys map[string]jsontext.Value
	if err := jsonkit.Unmarshal(b, &keys); err != nil {
		return err
	}
	if _, ok := keys["or"]; ok {
		f.Or = &QueryOrFilter{}
		return jsonkit.UnmarshalReadStrict(bytes.NewReader(b), f.Or)
	}
	f.OnField = &QueryFieldFilter{}
	return jsonkit.Unmarshal(b, f.OnField)
}

// Schema publishes the union: a filter on a field, or an or filter.
func (QueryFilter) Schema(r huma.Registry) *huma.Schema {
	return &huma.Schema{
		Description: "a condition on a field, or an or of groups of them",
		OneOf: []*huma.Schema{
			r.Schema(reflect.TypeFor[QueryFieldFilter](), true, ""),
			r.Schema(reflect.TypeFor[QueryOrFilter](), true, ""),
		},
	}
}
