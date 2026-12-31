package repoformat

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"

	"github.com/holistics/anfra/shared/jsonkit"
)

// dataScript is a kind of <script> a definition writes data in, for its code and for tools that run
// nothing: JSON whose strings may be written between backticks. A page has at most one of a kind.
type dataScript struct {
	scriptType string
	// name is how a message names it.
	name string
	// emptyAdvice says what to write in an empty one, and fillAdvice what to do about a ${}.
	emptyAdvice, fillAdvice string
}

// is reports whether script is one of s, by its type as a browser reads it.
func (s dataScript) is(script AppScript) bool {
	return strings.EqualFold(strings.Trim(script.Attrs["type"], "\t\n\f\r "), s.scriptType)
}

// read reads the one script of s in content into v, and answers where its values are. It answers
// nil and no issues when there is none, and nil and the issues when it isn't right.
func (s dataScript) read(content []byte, v any) (*scriptValues, []AppIssue) {
	found, issue := s.find(content)
	switch {
	case issue != nil:
		return nil, []AppIssue{*issue}
	case len(found) == 0:
		return nil, nil
	case len(found) > 1:
		return nil, []AppIssue{{Line: found[1].Line, Message: fmt.Sprintf(`This is a second <script type=%q>, and an app has only one. Put everything in the first, on line %d`, s.scriptType, found[0].Line)}}
	}
	return s.parse(newScriptText(found[0], asPageReads(found[0].Source)), v)
}

// DataScripts is each <script type=scriptType> in content, in order, as long as the document a
// browser builds from content has the same ones with the same text. Otherwise it answers why not:
// the HTML leaves it unclear where they are or what they hold. A page has at most one of a kind, and
// the caller says so about a second in its own words.
func DataScripts(content []byte, scriptType string) ([]AppScript, *AppIssue) {
	return dataScript{scriptType: scriptType}.find(content)
}

func (s dataScript) find(content []byte) ([]AppScript, *AppIssue) {
	var found []AppScript
	for _, script := range AppScripts(content) {
		if s.is(script) {
			found = append(found, script)
		}
	}
	page, ok := s.inPage(content)
	if ok && slices.EqualFunc(found, page, func(f AppScript, text string) bool { return asPageReads(f.Source).text == text }) {
		return found, nil
	}
	line := 1
	if len(found) > 0 {
		line = found[0].Line
	}
	return nil, &AppIssue{Line: line, Message: fmt.Sprintf(`The page's HTML leaves it unclear where its <script type=%q> is or what it holds. Close the script, put it directly in the <head> or <body>, outside any <svg> or <math>, and fix any tag before it that isn't closed`, s.scriptType)}
}

// inPage is the text of each script of s in the document a browser builds from content. AppScripts
// knows their lines but only follows the tags, so what the two don't agree on isn't read. One in an
// <svg> or a <math> reads as "", which no good one does. It is not ok when there is no document to
// compare with.
func (s dataScript) inPage(content []byte) (texts []string, ok bool) {
	if !bytes.Contains(bytes.ToLower(content), []byte(strings.TrimPrefix(s.scriptType, "application/"))) {
		return nil, true
	}
	doc, err := html.Parse(bytes.NewReader(content))
	if err != nil {
		return nil, false
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "template" && n.Namespace == "" {
			return
		}
		if n.Type == html.ElementNode && n.Data == "script" {
			script := AppScript{Attrs: map[string]string{}}
			for _, a := range n.Attr {
				script.Attrs[a.Key] = a.Val
			}
			for c := n.FirstChild; c != nil && n.Namespace == ""; c = c.NextSibling {
				script.Source += c.Data
			}
			if s.is(script) {
				texts = append(texts, asPageReads(script.Source).text)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return texts, true
}

// pageText is a script's text as the page's code reads it: a browser turns each line ending into a
// line feed, and a NUL into U+FFFD.
type pageText struct {
	text string
	// shifts are where text and the file's stop being the same length apart, in order.
	shifts []shift
}

// shift says that the text from at on is the file's from source on, up to the next shift.
type shift struct{ at, source int }

// asPageReads is source, a script's text in the file, as the page's code reads it.
func asPageReads(source string) pageText {
	var b strings.Builder
	b.Grow(len(source))
	var shifts []shift
	for i := 0; i < len(source); i++ {
		switch {
		case source[i] == '\r' && strings.HasPrefix(source[i+1:], "\n"):
			i++
			b.WriteByte('\n')
			shifts = append(shifts, shift{at: b.Len(), source: i + 1})
		case source[i] == '\r':
			b.WriteByte('\n')
		case source[i] == 0:
			b.WriteString("\uFFFD")
			shifts = append(shifts, shift{at: b.Len(), source: i + 1})
		default:
			b.WriteByte(source[i])
		}
	}
	return pageText{text: b.String(), shifts: shifts}
}

// sourceOffset is where in the file's text the byte at offset comes from.
func (t pageText) sourceOffset(offset int) int {
	after := sort.Search(len(t.shifts), func(i int) bool { return t.shifts[i].at > offset })
	if after == 0 {
		return offset
	}
	last := t.shifts[after-1]
	return last.source + offset - last.at
}

// scriptText is a script's text, and where it is in the definition.
type scriptText struct {
	pageText
	line, offset int
	newlines     []int
}

func newScriptText(script AppScript, text pageText) scriptText {
	t := scriptText{pageText: text, line: script.Line, offset: script.Offset}
	for i := range len(text.text) {
		if text.text[i] == '\n' {
			t.newlines = append(t.newlines, i)
		}
	}
	return t
}

// lineAt is the line of the definition that the text's byte at offset is on.
func (t scriptText) lineAt(offset int) int {
	before, _ := slices.BinarySearch(t.newlines, offset)
	return t.line + before
}

// span is the part of the definition that the text from start up to end comes from.
func (t scriptText) span(start, end int, raw bool) Span {
	return Span{Start: t.offset + t.sourceOffset(start), End: t.offset + t.sourceOffset(end), Raw: raw}
}

// parse reads text into v, strictly, and answers where its values are.
func (s dataScript) parse(text scriptText, v any) (*scriptValues, []AppIssue) {
	if strings.TrimSpace(text.text) == "" {
		return nil, []AppIssue{{Line: text.line, Message: fmt.Sprintf("The %s is empty. %s, or remove the script", s.name, s.emptyAdvice)}}
	}
	quoted, issue := s.quoteRawStrings(text.text)
	if issue != nil {
		return nil, []AppIssue{{Line: text.lineAt(issue.offset), Message: issue.message}}
	}
	values, wrong := s.scan(quoted, text)
	if wrong != nil {
		return nil, []AppIssue{*wrong}
	}
	if err := jsonkit.UnmarshalStrict(quoted.json, v); err != nil {
		return nil, []AppIssue{s.jsonIssue(err, func(offset int64) int { return text.lineAt(quoted.sourceOffset(int(offset))) })}
	}
	return values, nil
}

// rawString is a string written between backticks: where it is in the script's text, and in the
// JSON it was turned into.
type rawString struct{ start, end, jsonStart, jsonEnd int }

// quotedJSON is a script's text with each raw string turned into a JSON string.
type quotedJSON struct {
	json []byte
	raw  []rawString
}

// sourceOffset is where in the script's text the JSON's byte at offset comes from. For one in a
// raw string, it's where the raw string starts.
func (q quotedJSON) sourceOffset(offset int) int {
	after := sort.Search(len(q.raw), func(i int) bool { return q.raw[i].jsonStart > offset })
	if after == 0 {
		return offset
	}
	r := q.raw[after-1]
	if offset < r.jsonEnd {
		return r.start
	}
	return r.end + offset - r.jsonEnd
}

// stringSpan is where the string from start to its last byte, end, in the JSON is in the definition.
func (q quotedJSON) stringSpan(start, end int, text scriptText) Span {
	if i, raw := slices.BinarySearchFunc(q.raw, start, func(r rawString, start int) int { return cmp.Compare(r.jsonStart, start) }); raw {
		return text.span(q.raw[i].start+1, q.raw[i].end-1, true)
	}
	return text.span(q.sourceOffset(start+1), q.sourceOffset(end), false)
}

type textIssue struct {
	offset  int
	message string
}

// quoteRawStrings turns text, JSON whose strings may be written between backticks, into JSON. Text
// between backticks is kept exactly as written: it has no escapes, and no ${}. Every other mistake
// is left for the JSON parser to refuse. The SDK's quoteRawStrings is the same scan.
func (s dataScript) quoteRawStrings(text string) (quotedJSON, *textIssue) {
	var q quotedJSON
	for i := 0; i < len(text); {
		switch text[i] {
		case '"':
			end := jsonStringEnd(text, i)
			if end < 0 {
				q.json = append(q.json, text[i:]...)
				return q, nil
			}
			q.json = append(q.json, text[i:end]...)
			i = end
		case '`':
			length := strings.IndexByte(text[i+1:], '`')
			if length < 0 {
				return q, &textIssue{i, "This backtick is never closed. End the text it starts with another backtick"}
			}
			raw, end := text[i+1:i+1+length], i+length+2
			if at := strings.Index(raw, "${"); at >= 0 {
				return q, &textIssue{i + 1 + at, fmt.Sprintf("There's a ${ between backticks, but the %s is read as text, so nothing fills it in. %s", s.name, s.fillAdvice)}
			}
			if strings.HasPrefix(strings.TrimLeft(text[end:], " \t\n\r"), ":") {
				return q, &textIssue{i, fmt.Sprintf("A key can't be in backticks. Write it as %q", raw)}
			}
			start := len(q.json)
			q.json = appendQuoted(q.json, raw)
			q.raw = append(q.raw, rawString{start: i, end: end, jsonStart: start, jsonEnd: len(q.json)})
			i = end
		default:
			q.json = append(q.json, text[i])
			i++
		}
	}
	return q, nil
}

// jsonStringEnd is where the JSON string that starts at i ends, or -1 when it isn't closed on its
// line, as one must be.
func jsonStringEnd(text string, i int) int {
	for i++; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		case '\n':
			return -1
		}
	}
	return -1
}

// appendQuoted appends s to b as a JSON string. Invalid UTF-8 is kept, for the parser to refuse.
func appendQuoted(b []byte, s string) []byte {
	b = append(b, '"')
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b = append(b, '\\', c)
		case c < ' ':
			b = fmt.Appendf(b, `\u%04x`, c)
		default:
			b = append(b, c)
		}
	}
	return append(b, '"')
}

// Span is where a string is in a definition: the bytes from Start up to End, without the quotes or
// backticks around them. Raw is whether those are backticks, between which nothing is escaped. The
// bytes can differ from the string read: an escape, or a CRLF, is there as it's written.
type Span struct {
	Start, End int
	Raw        bool
}

// scriptValues is where each value of a data script is in the definition.
type scriptValues struct {
	// values is every value, the whole of the script's object first.
	values []sourceValue
	// inside is the index in values of what an object or a list holds.
	inside map[valueKey]int
}

// sourceValue is the line a value starts on, and a string's span: for any other value, it's zero.
type sourceValue struct {
	line int
	span Span
}

// valueKey is a key of an object, or an index of a list, that is itself at container in values.
type valueKey struct {
	container int
	key       string
}

const (
	// maxDataScriptDepth is deeper than any key of a data script nests.
	maxDataScriptDepth = 8
	// maxDataScriptNameLength is the longest a name can be, in characters. A mapping's id repeats the
	// names it's between, and a message the names above a mistake. The SDK has the same limit.
	maxDataScriptNameLength = 100
	// maxDataScriptIssues is how many mistakes are told at once.
	maxDataScriptIssues = 20
)

// scan finds where q's values are, and what keeps it from being JSON, a name that's too long, and a
// null, which would otherwise read as a value left out. q is text with its raw strings quoted.
func (s dataScript) scan(q quotedJSON, text scriptText) (*scriptValues, *AppIssue) {
	found := &scriptValues{inside: map[valueKey]int{}}
	lineAt := func(offset int64) int { return text.lineAt(q.sourceOffset(int(offset))) }
	dec := jsontext.NewDecoder(bytes.NewReader(q.json))
	var open []int  // the objects and lists being read, by index in found.values, the outermost first
	var name string // the last name read, whose value comes next
	for {
		before := int(dec.InputOffset())
		token, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			return found, nil
		}
		if err != nil {
			issue := s.jsonIssue(err, lineAt)
			return nil, &issue
		}
		end := dec.InputOffset() - 1
		if dec.StackDepth() > maxDataScriptDepth {
			return nil, &AppIssue{Line: lineAt(end), Message: "The " + s.name + " nests objects and lists deeper than any of its keys take"}
		}
		kind := token.Kind()
		switch kind {
		case jsontext.KindEndObject, jsontext.KindEndArray:
			open = open[:len(open)-1]
			continue
		case jsontext.KindNull:
			return nil, &AppIssue{Line: lineAt(end), Message: fmt.Sprintf("In the %s, %s is null. Give it a value, or leave it out", s.name, place(dec.StackPointer()))}
		}
		if len(open) > 0 {
			// An object's length counts its names and its values.
			container, length := dec.StackIndex(len(open))
			key := strconv.FormatInt(length-1, 10)
			if container == jsontext.KindBeginObject {
				if length%2 == 1 {
					name = token.String()
					if n := utf8.RuneCountInString(name); n > maxDataScriptNameLength {
						return nil, &AppIssue{Line: lineAt(end), Message: fmt.Sprintf("The %s has a name of %d characters, and the longest it can be is %d. Shorten it", s.name, n, maxDataScriptNameLength)}
					}
					continue
				}
				key = name
			}
			found.inside[valueKey{open[len(open)-1], key}] = len(found.values)
		}
		if kind == jsontext.KindBeginObject || kind == jsontext.KindBeginArray {
			open = append(open, len(found.values))
		}
		value := sourceValue{line: lineAt(end)}
		if kind == jsontext.KindString {
			// Only white space, a colon or a comma is between two tokens.
			start := before + bytes.IndexByte(q.json[before:], '"')
			value.span = q.stringSpan(start, int(end), text)
		}
		found.values = append(found.values, value)
	}
}

// at is the value at path, and whether there is one.
func (s *scriptValues) at(path ...string) (sourceValue, bool) {
	i := 0
	for _, key := range path {
		var ok bool
		if i, ok = s.inside[valueKey{i, key}]; !ok {
			return sourceValue{}, false
		}
	}
	return s.values[i], true
}

// Line is the line of the definition that the value at path starts on, such as that of
// Line("filters", "dates", "field").
func (s *scriptValues) Line(path ...string) int {
	v, _ := s.at(path...)
	return v.line
}

// Span is where the string at path is in the definition, and whether there is a string there. An
// item of a list is named by its index: Span("filters", "status", "default", "values", "0").
func (s *scriptValues) Span(path ...string) (Span, bool) {
	v, _ := s.at(path...)
	return v.span, v.span != Span{}
}

// scriptMistakes collects what's wrong with a script beyond its format.
type scriptMistakes struct {
	script dataScript
	values *scriptValues
	told   []AppIssue
	more   bool
}

// say adds the mistake message tells, at path. The message is made only when it's told: one can
// name every key of the script, and there can be as many mistakes.
func (m *scriptMistakes) say(path []string, message func() string) {
	if len(m.told) >= maxDataScriptIssues {
		m.more = true
		return
	}
	m.told = append(m.told, AppIssue{Line: m.values.Line(path...), Message: "In the " + m.script.name + ", " + message()})
}

// add adds a mistake of the value at path, whose name the message starts with.
func (m *scriptMistakes) add(path []string, format string, args ...any) {
	m.say(path, func() string { return strings.Join(path, ".") + " " + fmt.Sprintf(format, args...) })
}

// issues is the mistakes in the order of their lines, with one more to say there are others when
// there are over maxDataScriptIssues.
func (m *scriptMistakes) issues() []AppIssue {
	slices.SortStableFunc(m.told, func(a, b AppIssue) int { return cmp.Compare(a.Line, b.Line) })
	if !m.more {
		return m.told
	}
	return append(m.told, AppIssue{Line: m.told[len(m.told)-1].Line, Message: "The " + m.script.name + " has more mistakes than these. Fix these, then check it again"})
}

// valueError is what's wrong with a value of a data script, said to its author after the
// value's place in it.
type valueError string

func (e valueError) Error() string { return string(e) }

// place is how a message names the value at p: queries.kpis.aql.
func place(p jsontext.Pointer) string {
	if p == "" {
		return "the whole of it"
	}
	return strings.Join(slices.Collect(p.Tokens()), ".")
}

// jsonIssue is err, the JSON parser's, as the author reads it.
func (s dataScript) jsonIssue(err error, lineAt func(int64) int) AppIssue {
	in := "In the " + s.name + ", "
	if e, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
		line := lineAt(e.ByteOffset)
		if errors.Is(e.Err, jsontext.ErrDuplicateName) {
			return AppIssue{Line: line, Message: in + place(e.JSONPointer) + " is there twice. Keep one"}
		}
		return AppIssue{Line: line, Message: "The " + s.name + " isn't valid JSON: " + strings.TrimPrefix(e.Err.Error(), "jsontext: ") + ". Only text between backticks may differ from JSON, so check for a comment, a comma after the last item, or a missing quote"}
	}
	e, ok := errors.AsType[*jsonkit.SemanticError](err)
	if !ok {
		return AppIssue{Line: lineAt(0), Message: "The " + s.name + " can't be read: " + err.Error()}
	}
	line, at := lineAt(e.ByteOffset), place(e.JSONPointer)
	if why, ok := errors.AsType[valueError](e.Err); ok {
		return AppIssue{Line: line, Message: in + at + " " + string(why)}
	}
	switch {
	case errors.Is(e.Err, jsonkit.ErrUnknownName):
		return AppIssue{Line: line, Message: in + at + " isn't a key it takes here. " + keysOf(e.GoType)}
	case errors.Is(e.Err, strconv.ErrRange):
		return AppIssue{Line: line, Message: in + at + " is a number too large to hold"}
	}
	return AppIssue{Line: line, Message: in + at + " must be " + kindOf(e.GoType)}
}

// keysOf says which keys an object read into t takes.
func keysOf(t reflect.Type) string {
	var keys []string
	for f := range t.Fields() {
		if key := f.Tag.Get("json"); key != "" && key != "-" {
			keys = append(keys, key)
		}
	}
	return "Use " + oneOf(keys)
}

func kindOf(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "a string"
	case reflect.Float64:
		return "a number"
	case reflect.Slice:
		return "a list, [ … ]"
	}
	return "an object, { … }"
}

// oneOf lists words as a choice: a, b or c.
func oneOf(words []string) string {
	if len(words) == 1 {
		return words[0]
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
}

// names is m's keys, sorted.
func names[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
