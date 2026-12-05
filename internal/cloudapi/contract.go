package cloudapi

import (
	_ "embed"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// contractYAML is anfra-cloud's contract as this CLI was built against it:
// the ops it supports calling, for `anfra cloudapi`.
//
//go:embed openapi.yaml
var contractYAML []byte

// Op is an op of the org's server, as `anfra cloudapi` needs it: whether the
// CLI can call it, whether a call needs confirming, and what it takes and
// answers.
type Op struct {
	Name    string
	Summary string
	// ReadOnly: the op changes nothing.
	ReadOnly bool
	// Destructive: the op may delete or overwrite. An op that changes things
	// is, unless declared to only add to them.
	Destructive bool
	// AcceptsBearer: the op takes an org's bearer token, the credential `anfra
	// auth login` saves. The others take only a browser's session.
	AcceptsBearer bool
	// Input and Output are the op's request and answer, as JSON Schemas, with
	// every reference inlined but those that recur, kept once in $defs.
	Input, Output map[string]any
}

// KnownOp is the op named name in the contract this CLI was built against;
// ok is false when the contract has no such op.
func KnownOp(name string) (op Op, ok bool, err error) {
	c, err := readContract()
	if err != nil {
		return Op{}, false, err
	}
	raw, ok := c.ops[name]
	if !ok {
		return Op{}, false, nil
	}
	op = Op{Name: name}
	op.Summary, _ = raw["summary"].(string)
	op.ReadOnly, _ = raw["x-read-only"].(bool)
	op.Destructive, _ = raw["x-destructive"].(bool)
	security, _ := raw["security"].([]any)
	for _, s := range security {
		if scheme, _ := s.(map[string]any); scheme != nil {
			if _, bearer := scheme[securityBearer]; bearer {
				op.AcceptsBearer = true
			}
		}
	}
	op.Input = c.inlined(dig(raw, "requestBody", "content", "application/json", "schema"))
	op.Output = c.inlined(dig(raw, "responses", "200", "content", "application/json", "schema"))
	return op, true, nil
}

// securityBearer is the contract's name for an org's bearer token, among an
// op's security schemes.
const securityBearer = "oauthBearer"

// contract is the contract read: its ops by name, and its named schemas.
type contract struct {
	ops     map[string]map[string]any
	schemas map[string]any
}

// readContract is the embedded contract, read once.
var readContract = sync.OnceValues(func() (contract, error) {
	var doc map[string]any
	if err := yaml.Unmarshal(contractYAML, &doc); err != nil {
		return contract{}, fmt.Errorf("read anfra-cloud's contract: %w", err)
	}
	c := contract{ops: map[string]map[string]any{}}
	c.schemas, _ = dig(doc, "components", "schemas").(map[string]any)
	paths, _ := doc["paths"].(map[string]any)
	for _, item := range paths {
		methods, _ := item.(map[string]any)
		for _, o := range methods {
			op, _ := o.(map[string]any)
			if name, ok := op["operationId"].(string); ok {
				c.ops[name] = op
			}
		}
	}
	return c, nil
})

// dig is the value at keys in nested objects; nil where one is missing.
func dig(v any, keys ...string) any {
	for _, k := range keys {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

// schemaRef is how the contract refers to one of its named schemas.
const schemaRef = "#/components/schemas/"

// inlined is schema s with each reference to a named schema replaced by that
// schema, a copy. A schema that refers to itself, however deep, is kept once
// in $defs, and referred to there. nil for no schema.
func (c contract) inlined(s any) map[string]any {
	m, ok := s.(map[string]any)
	if !ok {
		return nil
	}
	recurs := map[string]bool{}
	out, _ := c.inline(m, nil, recurs).(map[string]any)
	defs := map[string]any{}
	for len(defs) < len(recurs) {
		for _, name := range slices.Sorted(maps.Keys(recurs)) {
			if _, done := defs[name]; !done {
				defs[name] = c.inline(c.schemas[name], []string{name}, recurs)
			}
		}
	}
	if len(defs) > 0 {
		out["$defs"] = defs
	}
	return out
}

// inline is v with references inlined, within the named schemas on path,
// noting in recurs each one referred to from within itself.
func (c contract) inline(v any, path []string, recurs map[string]bool) any {
	switch v := v.(type) {
	case map[string]any:
		out := map[string]any{}
		if ref, ok := v["$ref"].(string); ok {
			if name, named := strings.CutPrefix(ref, schemaRef); named {
				if slices.Contains(path, name) {
					recurs[name] = true
					out["$ref"] = "#/$defs/" + name
				} else if target, ok := c.inline(c.schemas[name], append(slices.Clone(path), name), recurs).(map[string]any); ok {
					maps.Copy(out, target)
				}
			}
		}
		for k, e := range v {
			if k != "$ref" {
				out[k] = c.inline(e, path, recurs) // beside a reference, as OpenAPI 3.1 allows, it adds to it
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = c.inline(e, path, recurs)
		}
		return out
	}
	return v
}
