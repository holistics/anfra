package anfranode

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/holistics/anfra/shared/jsonkit"
)

// AQLReferencesRequest mirrors anfra-node's aql.references params. It names no
// repo and no dataset: anfra-node reads the query's text alone.
type AQLReferencesRequest struct {
	AQL     string                `json:"aql"`
	Options *AQLReferencesOptions `json:"options,omitempty"`
}

// AQLReferencesOptions are the aql.references options. UseV2Compiler scopes the
// query's names as the AQL v2 compiler does; without options, anfra-node does too.
type AQLReferencesOptions struct {
	UseV2Compiler bool `json:"useV2Compiler"`
}

// AQLReferencesResult is what a query reads from its dataset, and the names it
// defines itself. Each list is in the query's order.
type AQLReferencesResult struct {
	Names       []NameReference
	Literals    []LiteralReference
	Definitions []AQLDefinition
	// Problems are what the lists may lack, as far as anfra-node can tell. It
	// says nothing of these, so no problems doesn't mean the lists are complete:
	//   - the relationship that with_relationships('a.b > c.d') names isn't listed
	//   - a string compared with a query function's parameter isn't listed
	//   - a column of a table passed as a query function's parameter is listed as
	//     the dataset's
	Problems []AQLReferencesProblem
}

// Span is a range of a query in UTF-8 bytes, End exclusive.
type Span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// NameReference is a name the query reads from its dataset: model.field, or a
// bare name, with no Model. A bare name may be a model, a field of the dataset,
// or a field of the model a table function reads. The query's text doesn't say
// which, so the caller compares it with the dataset's names.
type NameReference struct {
	Model string
	Name  string
	// Span includes the parentheses or brackets around the name, if any.
	Span Span
}

// LiteralReference is a string the query compares with a field.
type LiteralReference struct {
	Value string
	// Field is the compared field, model.field or a bare name.
	Field string
	// Span includes the quotes, and the parentheses around the string, if any.
	Span Span
}

// AQLDefinition is a name the query defines. A dataset's metric or field of the
// same name may be read in its place, so a caller compares the two.
type AQLDefinition struct {
	Kind AQLDefinitionKind `json:"kind"`
	// Model is the model a dimension is defined on, which is also listed as a name.
	Model string `json:"model"`
	Name  string `json:"name"`
	// Field is the field the name stands for as a whole, model.field or a bare
	// name, as revenue in "revenue: revenue". Empty when it stands for none.
	Field string `json:"field"`
	// Span covers Name alone, without Model.
	Span Span `json:"span"`
}

// AQLDefinitionKind is what a query defines a name as.
type AQLDefinitionKind string

const (
	DefinedColumn    AQLDefinitionKind = "column" // an alias
	DefinedConst     AQLDefinitionKind = "const"
	DefinedMetric    AQLDefinitionKind = "metric"
	DefinedDimension AQLDefinitionKind = "dimension"
	DefinedFunction  AQLDefinitionKind = "function"
	DefinedParameter AQLDefinitionKind = "parameter"
)

// AQLReferencesProblem is something aql.references could not list, at a 1-based
// line and column of the query. Message is for people, and may change.
type AQLReferencesProblem struct {
	Code    AQLReferencesProblemCode `json:"code"`
	Message string                   `json:"message"`
	Line    int                      `json:"line"`
	Column  int                      `json:"column"`
}

// AQLReferencesProblemCode is why aql.references could not list something.
type AQLReferencesProblemCode string

const (
	// ProblemAmbiguousName: a name is the query's own or the dataset's,
	// depending on the dataset.
	ProblemAmbiguousName AQLReferencesProblemCode = "ambiguous_name"
	// ProblemGlobalModule: a name is read from the global module, as ::revenue,
	// not from the dataset.
	ProblemGlobalModule AQLReferencesProblemCode = "global_module"
	// ProblemParseError: the query doesn't parse, so nothing is listed.
	ProblemParseError AQLReferencesProblemCode = "parse_error"
)

// AQLReferences lists the names and compared strings a query reads from its
// dataset, and the names it defines. A query that doesn't parse is a problem in
// the result, not an error.
func (c *Client) AQLReferences(ctx context.Context, req AQLReferencesRequest) (AQLReferencesResult, error) {
	var res AQLReferencesResult
	// Encoding the request would replace each invalid byte with a longer
	// character, and shift every span after it.
	if !utf8.ValidString(req.AQL) {
		return res, errors.New("aql.references: the query is not valid UTF-8")
	}
	err := c.Call(ctx, "aql.references", req, &res)
	return res, err
}

// UnmarshalJSON splits anfra-node's one list of references by kind. An unknown
// kind is an error, since a caller would otherwise miss what the query reads.
func (r *AQLReferencesResult) UnmarshalJSON(b []byte) error {
	var wire struct {
		References []struct {
			Kind  string `json:"kind"`
			Model string `json:"model"`
			Name  string `json:"name"`
			Value string `json:"value"`
			Field string `json:"field"`
			Span  Span   `json:"span"`
		} `json:"references"`
		Definitions []AQLDefinition        `json:"definitions"`
		Problems    []AQLReferencesProblem `json:"problems"`
	}
	if err := jsonkit.Unmarshal(b, &wire); err != nil {
		return err
	}
	*r = AQLReferencesResult{Definitions: wire.Definitions, Problems: wire.Problems}
	for _, ref := range wire.References {
		switch ref.Kind {
		case "name":
			r.Names = append(r.Names, NameReference{Model: ref.Model, Name: ref.Name, Span: ref.Span})
		case "literal":
			r.Literals = append(r.Literals, LiteralReference{Value: ref.Value, Field: ref.Field, Span: ref.Span})
		default:
			return fmt.Errorf("aql.references: unknown reference kind %q", ref.Kind)
		}
	}
	return nil
}
