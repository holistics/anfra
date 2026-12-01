package datasource

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// A value in data_sources.yml may refer to environment variables
// (docs/designs/data-sources-env.md):
//
//	${VAR}                 VAR's value, as text
//	${VAR:-default}        default when VAR is unset or empty
//	${VAR|fromjson}        VAR's value read as JSON, for the whole value only
//	$${                    a literal ${
//
// A value is parsed into its parts when the file is loaded, so a reference
// written wrong fails every command, and resolved only when the data source is
// asked for, so a variable that isn't set fails only that data source.

// filterFromJSON reads a variable's value as JSON.
const filterFromJSON = "fromjson"

// reference is one ${...} in a value.
type reference struct {
	name       string
	def        string // used when the variable is unset or empty
	hasDefault bool
	filter     string // "" or filterFromJSON
}

// part is a piece of a value: literal text, or a reference.
type part struct {
	text string
	ref  *reference
}

// parseValue is s split into its literal text and references. Without a
// reference, it is one part holding s.
func parseValue(s string) ([]part, error) {
	var parts []part
	var text strings.Builder
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "$${"):
			text.WriteString("${")
			i += 3
		case strings.HasPrefix(s[i:], "${"):
			end := strings.IndexByte(s[i+2:], '}')
			if end < 0 {
				return nil, errors.New("has a ${ with no closing }. To write a literal ${, write $${")
			}
			ref, err := parseReference(s[i+2 : i+2+end])
			if err != nil {
				return nil, err
			}
			if text.Len() > 0 {
				parts = append(parts, part{text: text.String()})
				text.Reset()
			}
			parts = append(parts, part{ref: &ref})
			i += 2 + end + 1
		default:
			text.WriteByte(s[i])
			i++
		}
	}
	if text.Len() > 0 || len(parts) == 0 {
		parts = append(parts, part{text: text.String()})
	}
	if len(parts) > 1 {
		for _, p := range parts {
			if p.ref != nil && p.ref.filter != "" {
				return nil, fmt.Errorf("has ${%s|%s} inside other text. |%s works only when ${...} is the whole value", p.ref.name, p.ref.filter, p.ref.filter)
			}
		}
	}
	return parts, nil
}

// parseReference is the reference written inside ${ and }.
func parseReference(inner string) (reference, error) {
	n := 0
	for n < len(inner) && isNameByte(inner[n], n == 0) {
		n++
	}
	if n == 0 {
		return reference{}, fmt.Errorf("has ${%s}, which doesn't start with a variable's name. A name is letters, digits and underscores, and doesn't start with a digit", inner)
	}
	ref := reference{name: inner[:n]}
	rest := inner[n:]
	if strings.HasPrefix(rest, ":-") {
		def := rest[2:]
		if bar := strings.IndexByte(def, '|'); bar >= 0 {
			def, rest = def[:bar], def[bar:]
		} else {
			rest = ""
		}
		if strings.Contains(def, "${") {
			return reference{}, fmt.Errorf("has a default in ${%s:-...} that refers to a variable, which a default can't do", ref.name)
		}
		ref.def, ref.hasDefault = def, true
	}
	if strings.HasPrefix(rest, "|") {
		if rest[1:] != filterFromJSON {
			return reference{}, fmt.Errorf("has ${%s%s}, but there is no |%s filter. Use |%s to read the value as JSON", ref.name, rest, rest[1:], filterFromJSON)
		}
		ref.filter = filterFromJSON
		rest = ""
	}
	if rest != "" {
		return reference{}, fmt.Errorf("has ${%s}, which isn't a reference anfra can read. Write ${NAME}, ${NAME:-default} or ${NAME|%s}", inner, filterFromJSON)
	}
	return ref, nil
}

func isNameByte(c byte, first bool) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || !first && c >= '0' && c <= '9'
}

// checkReferences checks every reference in n's values is written right,
// naming the key at fault. Keys are never read for references.
func checkReferences(n *yaml.Node, key string) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if _, err := parseValue(n.Value); err != nil {
			return fmt.Errorf("%s %w", key, err)
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			if err := checkReferences(n.Content[i+1], key+"."+n.Content[i].Value); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		for i, c := range n.Content {
			if err := checkReferences(c, fmt.Sprintf("%s[%d]", key, i)); err != nil {
				return err
			}
		}
	}
	return nil
}

// resolving is one data source's values being resolved: the variables it
// reads, and the names of those that aren't set, gathered so that one error
// names them all.
type resolving struct {
	vars  *variables
	unset []string
}

// resolve is n with every reference in its values replaced, as a new tree; n
// is left as it was, so a data source can be resolved again. A variable that
// isn't set is recorded in r.unset, and stands for empty text meanwhile.
func (r *resolving) resolve(n *yaml.Node) (*yaml.Node, error) {
	switch n.Kind {
	case yaml.AliasNode:
		return r.resolve(n.Alias)
	case yaml.ScalarNode:
		return r.resolveScalar(n)
	case yaml.MappingNode, yaml.SequenceNode, yaml.DocumentNode:
		out := *n
		out.Content = make([]*yaml.Node, len(n.Content))
		for i, c := range n.Content {
			if n.Kind == yaml.MappingNode && i%2 == 0 {
				out.Content[i] = c // a key
				continue
			}
			rc, err := r.resolve(c)
			if err != nil {
				return nil, err
			}
			out.Content[i] = rc
		}
		return &out, nil
	}
	return n, nil
}

func (r *resolving) resolveScalar(n *yaml.Node) (*yaml.Node, error) {
	if !strings.Contains(n.Value, "${") {
		return n, nil
	}
	parts, err := parseValue(n.Value)
	if err != nil {
		return nil, err // Load checked every value, so this is not reached
	}
	if len(parts) == 1 && parts[0].ref != nil && parts[0].ref.filter == filterFromJSON {
		value, ok, err := r.value(*parts[0].ref)
		if err != nil || !ok {
			return n, err
		}
		return fromJSON(parts[0].ref.name, value)
	}
	var text strings.Builder
	for _, p := range parts {
		if p.ref == nil {
			text.WriteString(p.text)
			continue
		}
		value, _, err := r.value(*p.ref)
		if err != nil {
			return nil, err
		}
		text.WriteString(value)
	}
	out := *n
	out.Value = text.String()
	out.Tag = "!!str"
	return &out, nil
}

// value is ref's value: its variable's, or its default when the variable is
// unset or empty. Not ok, the variable is unset with no default, and is
// recorded in r.unset.
func (r *resolving) value(ref reference) (string, bool, error) {
	value, set, err := r.vars.lookUp(ref.name)
	if err != nil {
		return "", false, err
	}
	if ref.hasDefault && value == "" {
		return ref.def, true, nil
	}
	if !set {
		if !slices.Contains(r.unset, ref.name) {
			r.unset = append(r.unset, ref.name)
		}
		return "", false, nil
	}
	return value, true, nil
}

// fromJSON is the YAML value that the JSON text in variable name's value
// describes. Numbers keep their exact text, and objects their keys' order. An
// error never quotes the value, which may hold a secret.
func fromJSON(name, text string) (*yaml.Node, error) {
	dec := jsontext.NewDecoder(strings.NewReader(text))
	n, err := jsonNode(dec)
	if err == nil {
		_, err = dec.ReadToken()
		if errors.Is(err, io.EOF) {
			return n, nil
		}
		if err == nil {
			return nil, fmt.Errorf("%s has more after its JSON value, so ${%s|%s} can't read it", name, name, filterFromJSON)
		}
	}
	return nil, notJSON(name, err)
}

func notJSON(name string, err error) error {
	where := ""
	var syntax *jsontext.SyntacticError
	switch {
	case errors.Is(err, io.EOF):
		where = " (it's empty)"
	case errors.Is(err, io.ErrUnexpectedEOF):
		where = " (it ends early)"
	case errors.As(err, &syntax):
		where = fmt.Sprintf(" (at character %d)", syntax.ByteOffset+1)
	}
	return fmt.Errorf("%s isn't valid JSON%s, so ${%s|%s} can't read it", name, where, name, filterFromJSON)
}

// jsonNode reads the next JSON value from dec as a YAML node.
func jsonNode(dec *jsontext.Decoder) (*yaml.Node, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}
	switch tok.Kind() {
	case '{', '[':
		n := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		end := jsontext.Kind('}')
		if tok.Kind() == '[' {
			n = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
			end = ']'
		}
		for dec.PeekKind() != end {
			if n.Kind == yaml.MappingNode {
				key, err := dec.ReadToken()
				if err != nil {
					return nil, err
				}
				n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key.String()})
			}
			value, err := jsonNode(dec)
			if err != nil {
				return nil, err
			}
			n.Content = append(n.Content, value)
		}
		if _, err := dec.ReadToken(); err != nil {
			return nil, err
		}
		return n, nil
	case '"':
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: tok.String()}, nil
	case '0':
		tag := "!!int"
		if strings.ContainsAny(tok.String(), ".eE") {
			tag = "!!float"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: tok.String()}, nil
	case 't', 'f':
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: tok.String()}, nil
	}
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}, nil
}
