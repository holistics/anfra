package usagestats

import (
	"bytes"
	"embed"
	"encoding/json/jsontext"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/holistics/anfra/shared/jsonkit"
)

// Other stands for a value that isn't on its list.
const Other = "other"

// Definition is one version of an event: its name, what it means, and its
// fields.
type Definition struct {
	Name    string
	Version int
	Doc     string
	Fields  []Field

	check func(raw []byte) error
}

// Field is one field of an event, and the values it may hold.
type Field struct {
	Name     string
	Type     FieldType
	Optional bool
	// Values are what a String or Strings field may hold; nil for the others.
	Values []string
	Doc    string

	index []int // where it is in its struct
	// open: its values come from outside anfra, so one that isn't listed
	// becomes Other rather than an error.
	open bool
}

// FieldType is what a field holds.
type FieldType string

const (
	Bool    FieldType = "boolean"
	Int     FieldType = "integer"
	String  FieldType = "string"
	Strings FieldType = "strings"
)

// Kind is a definition with the Go type of its fields, to make events with.
type Kind[F any] struct{ d *Definition }

// Definition is the kind's definition.
func (k Kind[F]) Definition() Definition { return *k.d }

//go:embed lists/*.txt
var listFiles embed.FS

var (
	eventName = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)
	fieldName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

	defined []*Definition
)

// Define defines a version of an event whose fields are F's: a struct of
// booleans, integers, strings and lists of strings. A string names the values
// it may hold, either in its tag (enum) or in a file under lists (list), for
// one whose values come from outside. Define panics, at startup, on a string
// with neither, on a field with no doc, and on an event defined twice.
func Define[F any](name string, version int, doc string) Kind[F] {
	if !eventName.MatchString(name) || version < 1 || doc == "" {
		panic(fmt.Sprintf("usagestats: event %q needs a dotted snake_case name, a version from 1 and a doc", name))
	}
	if _, dup := Lookup(name, version); dup {
		panic(fmt.Sprintf("usagestats: event %s version %d is defined twice", name, version))
	}
	d := &Definition{Name: name, Version: version, Doc: doc, Fields: mustFields[F]("event " + name)}
	d.check = func(raw []byte) error {
		var f F
		if err := strict(raw, &f); err != nil {
			return err
		}
		if err := checkPresent(d.Fields, raw); err != nil {
			return err
		}
		return checkValues(d.Fields, f)
	}
	defined = append(defined, d)
	return Kind[F]{d}
}

// Definitions is every version of every event, in definition order.
func Definitions() []Definition {
	out := make([]Definition, len(defined))
	for i, d := range defined {
		out[i] = *d
	}
	return out
}

// Lookup is the definition of an event's version.
func Lookup(name string, version int) (Definition, bool) {
	for _, d := range defined {
		if d.Name == name && d.Version == version {
			return *d, true
		}
	}
	return Definition{}, false
}

// Encode is fields as an event carries them, each value one its list has (New).
func (k Kind[F]) Encode(fields F) (jsontext.Value, error) {
	fields = listed(k.d.Fields, fields)
	if err := checkValues(k.d.Fields, fields); err != nil {
		return nil, fmt.Errorf("event %s: %w", k.d.Name, err)
	}
	return jsonkit.Marshal(fields)
}

// mustFields are the fields of struct type F, but for those named in except.
func mustFields[F any](of string, except ...string) []Field {
	t := reflect.TypeFor[F]()
	if t.Kind() != reflect.Struct {
		panic("usagestats: " + of + "'s fields aren't a struct")
	}
	fields := []Field{}
	for _, sf := range reflect.VisibleFields(t) {
		if slices.Contains(except, sf.Name) {
			continue
		}
		f, err := parseField(sf)
		if err != nil {
			panic(fmt.Sprintf("usagestats: %s, field %s: %v", of, sf.Name, err))
		}
		fields = append(fields, f)
	}
	return fields
}

func parseField(sf reflect.StructField) (Field, error) {
	name, options, _ := strings.Cut(sf.Tag.Get("json"), ",")
	f := Field{Name: name, Doc: sf.Tag.Get("doc"), Optional: slices.Contains(strings.Split(options, ","), "omitempty"), index: sf.Index}
	if !sf.IsExported() || !fieldName.MatchString(name) {
		return f, fmt.Errorf("it needs a snake_case json name")
	}
	if f.Doc == "" {
		return f, fmt.Errorf("it has no doc")
	}
	enum, list := sf.Tag.Get("enum"), sf.Tag.Get("list")
	switch {
	case sf.Type.Kind() == reflect.Bool:
		f.Type = Bool
	case sf.Type.Kind() == reflect.Int64:
		f.Type = Int
	case sf.Type.Kind() == reflect.String:
		f.Type = String
	case sf.Type == reflect.TypeFor[[]string]():
		f.Type = Strings
	default:
		return f, fmt.Errorf("a %s isn't a type a field may have", sf.Type)
	}
	if f.Type != String && f.Type != Strings {
		if enum != "" || list != "" {
			return f, fmt.Errorf("only a string has a list of values")
		}
		return f, nil
	}
	switch {
	case (enum == "") == (list == ""):
		return f, fmt.Errorf("a string needs its list of values, as either enum or list")
	case enum != "":
		f.Values = strings.Split(enum, ",")
		f.open = slices.Contains(f.Values, Other)
	default:
		b, err := listFiles.ReadFile("lists/" + list + ".txt")
		if err != nil {
			return f, err
		}
		f.Values, f.open = append(strings.Fields(string(b)), Other), true
	}
	return f, nil
}

// List is the values of a list, as its file has them, without Other.
func List(name string) []string {
	b, err := listFiles.ReadFile("lists/" + name + ".txt")
	if err != nil {
		panic("usagestats: no list " + name)
	}
	return strings.Fields(string(b))
}

// listed is v with each value its list doesn't have as Other, where values come
// from outside.
func listed[F any](fields []Field, v F) F {
	rv := reflect.ValueOf(&v).Elem()
	value := func(f Field, s string) string {
		if slices.Contains(f.Values, s) {
			return s
		}
		return Other
	}
	for _, f := range fields {
		if !f.open {
			continue
		}
		fv := rv.FieldByIndex(f.index)
		switch f.Type {
		case String:
			if s := fv.String(); s != "" {
				fv.SetString(value(f, s))
			}
		case Strings:
			var out []string
			for _, s := range fv.Interface().([]string) {
				out = append(out, value(f, s))
			}
			slices.Sort(out)
			fv.Set(reflect.ValueOf(slices.Compact(out)))
		case Bool, Int:
		}
	}
	return v
}

// checkValues refuses a string of v that isn't among its field's values, and a
// required one left empty. The value itself isn't in the error: it may be
// anything.
func checkValues[F any](fields []Field, v F) error {
	rv := reflect.ValueOf(v)
	for _, f := range fields {
		fv := rv.FieldByIndex(f.index)
		var values []string
		switch f.Type {
		case Bool, Int:
			continue
		case String:
			if s := fv.String(); s != "" || !f.Optional {
				values = []string{s}
			}
		case Strings:
			values = fv.Interface().([]string)
		}
		for _, s := range values {
			if !slices.Contains(f.Values, s) {
				return fmt.Errorf("%s has a value that isn't on its list", f.Name)
			}
		}
	}
	return nil
}

// checkPresent refuses the JSON object raw when it lacks a required field, or has
// it as null. Decoding alone reads either as 0 or false.
func checkPresent(fields []Field, raw []byte) error {
	var object map[string]jsontext.Value
	if err := jsonkit.Unmarshal(raw, &object); err != nil {
		return err
	}
	for _, f := range fields {
		if v, ok := object[f.Name]; !f.Optional && (!ok || v.Kind() == 'n') {
			return fmt.Errorf("%s is missing", f.Name)
		}
	}
	return nil
}

func strict(raw []byte, into any) error {
	return jsonkit.UnmarshalReadStrict(bytes.NewReader(raw), into)
}
