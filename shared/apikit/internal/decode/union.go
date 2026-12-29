package decode

import (
	"regexp"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/validation"
)

// explainUnions replaces each error that says a value matches none of a union's variants (a oneOf)
// with what's wrong with the value as the variant it's closest to, so that a filter with no
// operator is told so. schema is the input's. An error it can't explain stays as it is.
func explainUnions(reg huma.Registry, schema *huma.Schema, errs []error) []error {
	out := make([]error, 0, len(errs))
	for _, err := range errs {
		d, ok := err.(*huma.ErrorDetail)
		if !ok || d.Message != validation.MsgExpectedMatchExactlyOneSchema {
			out = append(out, err)
			continue
		}
		explained := explainUnion(reg, schemaAt(reg, schema, d.Location), d)
		if len(explained) == 0 {
			explained = []error{err}
		}
		out = append(out, explained...)
	}
	return out
}

// explainUnion is what's wrong with d's value as the closest variant of union, or none when union
// isn't a union of object types.
func explainUnion(reg huma.Registry, union *huma.Schema, d *huma.ErrorDetail) []error {
	obj, ok := d.Value.(map[string]any)
	if !ok || union == nil {
		return nil
	}
	if _, group := groupOf(union.OneOf); group {
		return nil // violations says what is wrong with an exactly-one group
	}
	closest := closestVariant(reg, union.OneOf, obj)
	if closest == nil {
		return nil
	}
	// Checked as an input of its own, so a union inside the variant is explained the same way, then
	// located where it is in the input.
	res := &huma.ValidateResult{}
	huma.Validate(reg, closest, huma.NewPathBuffer(nil, 0), huma.ModeWriteToServer, obj, res)
	out := explainUnions(reg, closest, res.Errors)
	for _, err := range out {
		if inner, ok := err.(*huma.ErrorDetail); ok {
			inner.Location = within(d.Location, inner.Location)
		}
	}
	return out
}

// within is location, a huma location in the value at parent, from parent's root.
func within(parent, location string) string {
	if location == "" || parent == "" || location[0] == '[' {
		return parent + location
	}
	return parent + "." + location
}

// closestVariant is the object type in variants that obj sets the largest share of the required
// fields of, the first of equals. Nil when there's none.
func closestVariant(reg huma.Registry, variants []*huma.Schema, obj map[string]any) *huma.Schema {
	var closest *huma.Schema
	best := -1.0
	for _, v := range variants {
		v = resolve(reg, v)
		if v == nil || v.Type != huma.TypeObject {
			continue
		}
		set := 0
		for _, name := range v.Required {
			if _, ok := obj[name]; ok {
				set++
			}
		}
		share := 0.0
		if len(v.Required) > 0 {
			share = float64(set) / float64(len(v.Required))
		}
		if share > best {
			closest, best = v, share
		}
	}
	return closest
}

// pathStep is a step of a huma location, such as filters or [0] in input.filters[0].
var pathStep = regexp.MustCompile(`\[\d+\]|[^.\[\]]+`)

// schemaAt is the schema of the value at location, a huma location, in a value of s. Nil when it
// isn't reached through properties and items alone.
func schemaAt(reg huma.Registry, s *huma.Schema, location string) *huma.Schema {
	s = resolve(reg, s)
	for _, step := range pathStep.FindAllString(location, -1) {
		if s == nil {
			return nil
		}
		if step[0] == '[' {
			s = resolve(reg, s.Items)
		} else {
			s = resolve(reg, s.Properties[step])
		}
	}
	return s
}

// resolve follows s's reference, if it is one.
func resolve(reg huma.Registry, s *huma.Schema) *huma.Schema {
	for s != nil && s.Ref != "" {
		s = reg.SchemaFromRef(s.Ref)
	}
	return s
}
