package decode

import (
	"reflect"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holistics/anfra/shared/apperr"
)

// shape is a union of two object types, one of which holds shapes of its own.
type shape struct{}

type circle struct {
	Center string `json:"center"`
	Radius int    `json:"radius"`
}

type group struct {
	Shapes []shape `json:"shapes"`
}

func (shape) Schema(r huma.Registry) *huma.Schema {
	return &huma.Schema{OneOf: []*huma.Schema{
		r.Schema(reflect.TypeFor[circle](), true, ""),
		r.Schema(reflect.TypeFor[group](), true, ""),
	}}
}

type drawing struct {
	Shapes []shape `json:"shapes"`
}

// A value that matches no variant of a union is told what's wrong with it as the variant it's
// closest to, however deep, rather than that it matched none.
func TestAUnionsErrorsAreItsClosestVariants(t *testing.T) {
	reg := huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	required := func(field string) apperr.Violation { return v(field, "required", "Required.") }
	for _, tc := range []struct {
		name, in string
		want     apperr.Violations
	}{
		{"a field missing", `{"shapes":[{"center":"a"}]}`, apperr.Violate(required("shapes[0].radius"))},
		{"a field of the wrong type", `{"shapes":[{"center":"a","radius":"b"}]}`,
			apperr.Violate(v("shapes[0].radius", "invalid", "Must be an integer; got a string."))},
		{"a union in a variant", `{"shapes":[{"shapes":[{"center":"a","radius":1},{"radius":1}]}]}`,
			apperr.Violate(required("shapes[0].shapes[1].center"))},
		{"a field of another variant", `{"shapes":[{"shapes":[],"center":"a"}]}`,
			apperr.Violate(v("shapes[0].center", "unknown", "Not a field of this input. Field names are snake_case and case-sensitive."))},
		{"none of either's fields: the first", `{"shapes":[{}]}`,
			apperr.Violate(required("shapes[0].center"), required("shapes[0].radius"))},
		{"not an object", `{"shapes":["a"]}`,
			apperr.Violate(v("shapes[0]", "invalid", "Expected value to match exactly one schema but matched none."))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Input[drawing](reg, []byte(tc.in))
			got, _ := apperr.DetailsOf(err, apperr.InvalidRequest)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("violations = %+v, want %+v", got, tc.want)
			}
		})
	}
}
