package anfranode

import (
	"context"
	"fmt"

	"github.com/holistics/anfra/shared/jsonkit"
)

// The two parser calls the template mapper reads an app with. Both are pure and
// read-only: they read no repo, so they take no RepoRef. See docs/designs/templates.md.

// Span is a range of a call's input in UTF-8 bytes: Start inclusive, End
// exclusive. Bytes, because Go slices the input as bytes.
type Span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// Of is the text of src the span covers. It panics when the span is out of src,
// as slicing does: anfra-node answers spans of the input it was given.
func (s Span) Of(src string) string { return src[s.Start:s.End] }

// Len is the span's length in bytes.
func (s Span) Len() int { return s.End - s.Start }

// Shifted is the span moved by by bytes: into a larger text when by is where
// the input starts in it, back out when by is negative.
func (s Span) Shifted(by int) Span { return Span{Start: s.Start + by, End: s.End + by} }

// Problem is what a call could not fully handle, at a 1-based line and column of
// its input. Code is stable, for callers to branch on; Message is for people and
// may change. The column counts UTF-16 code units.
type Problem[Code ~string] struct {
	Code    Code   `json:"code"`
	Message string `json:"message"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
}

// AppExtract lists what an app's inline scripts write that the mapper rewrites
// or check refuses: SDK calls with literal arguments, tagged AQL fragments,
// dataset handles, raw escapes and the strict flag. html is the app's HTML,
// valid UTF-8.
func (c *Client) AppExtract(ctx context.Context, html string) (AppExtractResult, error) {
	var res AppExtractResult
	err := c.Call(ctx, "app.extract", struct {
		HTML string `json:"html"`
	}{html}, &res)
	return res, err
}

// SDKMethod is a Data App SDK method whose literal arguments app.extract reads.
type SDKMethod string

const (
	MethodCreateQuery     SDKMethod = "createQuery"
	MethodCreateFilter    SDKMethod = "createFilter"
	MethodMapControl      SDKMethod = "mapControl"
	MethodCreateDateDrill SDKMethod = "createDateDrill"
	MethodMapCrossFilter  SDKMethod = "mapCrossFilter"
)

// SDKArg is which argument of a call a literal is.
type SDKArg string

const (
	ArgDataset SDKArg = "dataset"
	ArgAQL     SDKArg = "aql"
	ArgField   SDKArg = "field"
)

// HoleKind is what a hole's expression is.
type HoleKind string

const (
	// HoleStringLiteral: a string literal, or a template literal without `${}`.
	HoleStringLiteral HoleKind = "string_literal"
	// HoleConstString: a name bound, where the hole reads it, to a const whose
	// initializer is a string literal.
	HoleConstString HoleKind = "const_string"
	// HoleOther: anything else, a fragment or a runtime value among them.
	HoleOther HoleKind = "other"
)

// AppExtractProblemCode is why app.extract could not read part of an app.
type AppExtractProblemCode string

const (
	// ProblemDynamicArgument: a recognized call's arguments are built at runtime.
	// The one problem an app that builds queries at runtime, or passes fragments
	// and dataset handles, is expected to have: check ignores it in a template
	// with modeling, where every createQuery and createFilter of a strict app
	// reports it.
	ProblemDynamicArgument AppExtractProblemCode = "dynamic_argument"
	// ProblemDynamicDataset: an Anfra.dataset name that is not a literal.
	ProblemDynamicDataset AppExtractProblemCode = "dynamic_dataset"
	// ProblemEscapedLiteral: a literal argument, dataset name or tagged literal
	// with an escape sequence.
	ProblemEscapedLiteral AppExtractProblemCode = "escaped_literal"
	// ProblemCallShape: a recognized call with the wrong number of arguments, or
	// a key given twice.
	ProblemCallShape AppExtractProblemCode = "call_shape"
	// ProblemUnreadableScript: a script that cannot be read, so it may hide a call.
	ProblemUnreadableScript AppExtractProblemCode = "unreadable_script"
	// ProblemAliasedSDKName: Anfra, its aql tag, Anfra.dataset or Anfra.createApp
	// is read where its use cannot be followed, so a fragment, a handle, a raw
	// or the strict flag may go unlisted.
	ProblemAliasedSDKName AppExtractProblemCode = "aliased_sdk_name"
)

// AppExtractResult is app.extract's answer.
type AppExtractResult struct {
	Calls     []ExtractedCall     `json:"calls"`
	Fragments []ExtractedFragment `json:"fragments"`
	Datasets  []ExtractedDataset  `json:"datasets"`
	Raws      []ExtractedRaw      `json:"raws"`
	// Strict is whether the app calls Anfra.createApp and each call's
	// declaration has the literal strict: true.
	Strict   bool                             `json:"strict"`
	Problems []Problem[AppExtractProblemCode] `json:"problems"`
}

// ExtractedCall is an SDK call, with the literals it is given.
type ExtractedCall struct {
	Method SDKMethod `json:"method"`
	// Name is the first argument, when it is a string literal. Nil when it is
	// not, which an empty literal is not.
	Name *string        `json:"name,omitempty"`
	Line int            `json:"line"`
	Args []ExtractedArg `json:"args"`
}

// ExtractedArg is a literal argument of a call.
type ExtractedArg struct {
	Arg SDKArg `json:"arg"`
	// Value is the literal's source text, which is its value: a literal with an
	// escape sequence is a problem.
	Value string `json:"value"`
	// Span is the literal's contents, without its quotes or backticks.
	Span Span `json:"span"`
}

// ExtractedChunk is a stretch of AQL text a tagged literal writes, between its
// backticks and its holes.
type ExtractedChunk struct {
	Value string `json:"value"`
	Span  Span   `json:"span"`
}

// ExtractedHole is a ${...} of a tagged literal.
type ExtractedHole struct {
	Kind HoleKind `json:"kind"`
	// Span is the whole hole, from its ${ to its }.
	Span Span `json:"span"`
}

// ExtractedFragment is a template literal tagged aql or <receiver>.aql, wherever
// the scripts write one. A fragment written in another's hole is listed on its
// own, and is a hole of kind HoleOther in the outer one.
type ExtractedFragment struct {
	Line int `json:"line"`
	// Span is the literal's contents, without its backticks: its chunks and
	// holes, in order. The fragment's text is Span.Of(html).
	Span Span `json:"span"`
	// Chunks has one more than Holes: the text before, between and after them,
	// some of it empty.
	Chunks []ExtractedChunk `json:"chunks"`
	Holes  []ExtractedHole  `json:"holes"`
}

// HoleSpans is the spans of the fragment's holes, relative to the fragment's
// own text: the Holes of an AQLFragmentRequest.
func (f ExtractedFragment) HoleSpans() []Span {
	spans := make([]Span, len(f.Holes))
	for i, h := range f.Holes {
		spans[i] = h.Span.Shifted(-f.Span.Start)
	}
	return spans
}

// ExtractedDataset is the name an Anfra.dataset('<name>') call is given.
type ExtractedDataset struct {
	// Value is the literal's source text, which is its value.
	Value string `json:"value"`
	// Span is the literal's contents, without its quotes or backticks.
	Span Span `json:"span"`
	Line int  `json:"line"`
}

// ExtractedRaw is a use of aql.raw or <receiver>.aql.raw: a call with any
// argument, or a template literal it tags.
type ExtractedRaw struct {
	Line int `json:"line"`
	// Span is the whole expression: a call to its closing parenthesis, a tagged
	// literal to its backtick.
	Span Span `json:"span"`
}

// AQLReferencesOptions are the options both modes of aql.references take.
type AQLReferencesOptions struct {
	// UseV2Compiler scopes names as the AQL v2 resolver does; false scopes them
	// as the legacy checker does. Nil is anfra-node's default, true.
	UseV2Compiler *bool `json:"useV2Compiler,omitempty"`
}

// AQLQueryRequest is aql.references in whole-query mode: one AQL query.
type AQLQueryRequest struct {
	AQL     string
	Options AQLReferencesOptions
}

// AQLFragmentRequest is aql.references in fragment mode: the contents of one
// tagged literal, holes included. Holes are the spans of its ${...}, relative
// to AQL, in order. A fragment with no holes has none: that is still fragment
// mode, whether Holes is nil or empty, because AQLFragmentReferences always
// sends the list.
type AQLFragmentRequest struct {
	AQL     string
	Holes   []Span
	Options AQLReferencesOptions
}

// AQLReferences lists a whole AQL query's references.
func (c *Client) AQLReferences(ctx context.Context, req AQLQueryRequest) (AQLReferencesResult, error) {
	return c.aqlReferences(ctx, struct {
		AQL     string               `json:"aql"`
		Options AQLReferencesOptions `json:"options,omitzero"`
	}{req.AQL, req.Options})
}

// AQLFragmentReferences lists the references of one tagged literal. anfra-node
// takes "holes" as the switch to fragment mode, even empty, so the field is
// always on the wire, as an array.
func (c *Client) AQLFragmentReferences(ctx context.Context, req AQLFragmentRequest) (AQLReferencesResult, error) {
	holes := req.Holes
	if holes == nil {
		holes = []Span{}
	}
	return c.aqlReferences(ctx, struct {
		AQL     string               `json:"aql"`
		Holes   []Span               `json:"holes"`
		Options AQLReferencesOptions `json:"options,omitzero"`
	}{req.AQL, holes, req.Options})
}

func (c *Client) aqlReferences(ctx context.Context, params any) (AQLReferencesResult, error) {
	var res AQLReferencesResult
	err := c.Call(ctx, "aql.references", params, &res)
	return res, err
}

// AQLReferencesProblemCode is why aql.references could not fully read its input.
type AQLReferencesProblemCode string

const (
	// ProblemGlobalModule: a name read from the global module (::revenue), which a
	// mapping cannot rewrite. It is not listed.
	ProblemGlobalModule AQLReferencesProblemCode = "global_module"
	// ProblemAmbiguousModel: a bare model name where the same name also qualifies
	// a field.
	ProblemAmbiguousModel AQLReferencesProblemCode = "ambiguous_model"
	// ProblemParseError: the AQL does not parse, in whole-query mode.
	ProblemParseError AQLReferencesProblemCode = "parse_error"
	// ProblemUnparsableFragment: the fragment parses neither as it is, nor as a
	// list of measures or of conditions.
	ProblemUnparsableFragment AQLReferencesProblemCode = "unparsable_fragment"
	// ProblemMisplacedHole: a hole that does not stand where a whole name or
	// value can: inside a string or date literal, or joined to the text around it.
	ProblemMisplacedHole AQLReferencesProblemCode = "misplaced_hole"
	// ProblemHoleInName: a hole that is part of a dotted name, ${m}.status.
	ProblemHoleInName AQLReferencesProblemCode = "hole_in_name"
)

// AQLReferencesResult is aql.references' answer. anfra-node lists the two kinds
// of reference together, in source order; they are two lists here, each in that
// order.
type AQLReferencesResult struct {
	Fields   []FieldReference
	Literals []LiteralReference
	Problems []Problem[AQLReferencesProblemCode]
}

// FieldReference is a name the query reads from its dataset: model.field, or a
// bare name.
type FieldReference struct {
	// Model is empty for a bare name; a model's name is never empty.
	Model string `json:"model,omitempty"`
	Name  string `json:"name"`
	Span  Span   `json:"span"`
}

// LiteralReference is a string literal compared with a field: ==, !=, in, is,
// their negations, or a param's.
type LiteralReference struct {
	// Value is the text between the quotes.
	Value string `json:"value"`
	// Field is the compared field's full name, model.field or a bare name.
	Field string `json:"field"`
	// Span includes the quotes.
	Span Span `json:"span"`
}

// UnmarshalJSON reads anfra-node's one list of references into the two kinds.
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
		Problems []Problem[AQLReferencesProblemCode] `json:"problems"`
	}
	if err := jsonkit.Unmarshal(b, &wire); err != nil {
		return err
	}
	*r = AQLReferencesResult{Problems: wire.Problems}
	for _, ref := range wire.References {
		switch ref.Kind {
		case "field":
			r.Fields = append(r.Fields, FieldReference{Model: ref.Model, Name: ref.Name, Span: ref.Span})
		case "literal":
			r.Literals = append(r.Literals, LiteralReference{Value: ref.Value, Field: ref.Field, Span: ref.Span})
		default:
			return fmt.Errorf("aql.references: unknown reference kind %q", ref.Kind)
		}
	}
	return nil
}
