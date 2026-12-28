package repoconfig

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/internal/robustio"
	"github.com/holistics/anfra/shared/repoconfig"
)

// Set sets key to value, a bool, a string, or a []string, in the settings file
// at path, as git config sets a key: the file is parsed only to find where
// things are, and the new file is the old one's bytes with the setting's own
// replaced, so comments, order and formatting are untouched. It's written to a
// lock file and renamed over the original, so a reader sees one or the other and
// two writers cannot interleave.
//
//   - No file: it is created.
//   - No such setting: it's added first in its section, or in a new section at
//     the end.
//   - A list with an item a line: the lines of the items that go are removed, and
//     new items follow the last.
//   - Another value on one line: its bytes are replaced.
//   - Anything else (flow style, a value spanning lines): refused, naming the
//     value to set by hand, rather than guessed at.
//
// It doesn't judge the setting: CheckChange does.
func Set(path string, key repoconfig.Key, value any) error {
	if err := change(path, key, value); err != nil {
		return fmt.Errorf("can't set %s in %s: %w. Set %s to %v yourself", key, path, err, key, value)
	}
	return nil
}

// Unset removes key from the settings file at path, as Set changes it. The
// section it was in stays.
func Unset(path string, key repoconfig.Key) error {
	if err := change(path, key, nil); err != nil {
		return fmt.Errorf("can't unset %s in %s: %w. Remove %s yourself", key, path, err, key)
	}
	return nil
}

func change(path string, key repoconfig.Key, value any) error {
	original, err := os.ReadFile(path) //nolint:gosec // G304: a settings file of the repo anfra runs in
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	edited, err := edit(original, key, value)
	if err != nil || bytes.Equal(edited, original) {
		return err
	}
	return replaceFile(path, edited)
}

// CheckChange is why the repo at dir can't run with key set to value in its
// settings file, or without it when value is nil: a value the setting doesn't
// take, or one that contradicts another setting. The member's own file counts,
// as it does when anfra reads the settings.
func CheckChange(dir string, key repoconfig.Key, value []byte) error {
	shared, local, err := ReadLayers(dir)
	if err != nil {
		return err
	}
	shared = slices.DeleteFunc(shared, func(s repoconfig.Setting) bool { return s.Key == key })
	if value != nil {
		shared = append(shared, repoconfig.Setting{Key: key, Value: value})
	}
	for _, layers := range [][][]repoconfig.Setting{{shared}, {shared, local}} {
		c, broken := repoconfig.Layer(layers...)
		if len(broken) > 0 {
			return broken[0].Err
		}
		if err := c.Check(); err != nil {
			return err
		}
	}
	return nil
}

// edit is original with key set to value, or without key when value is nil. The
// result is read again, and refused unless that setting is all that changed.
func edit(original []byte, key repoconfig.Key, value any) ([]byte, error) {
	edited, err := editLines(original, key, value)
	if err != nil {
		return nil, err
	}
	want, err := leaves(original)
	if err != nil {
		return nil, err
	}
	delete(want, key.String())
	if value != nil {
		want[key.String()] = plain(value)
	}
	if got, err := leaves(edited); err != nil || !maps.EqualFunc(got, want, reflect.DeepEqual) {
		return nil, fmt.Errorf("%s isn't written in a way anfra can change", key)
	}
	return edited, nil
}

// leaves are the values in a YAML mapping, by their dotted path. A section or a
// key with nothing under it has none.
func leaves(src []byte) (map[string]any, error) {
	var root any
	if err := yaml.Unmarshal(src, &root); err != nil {
		return nil, fmt.Errorf("it isn't valid YAML: %w", err)
	}
	out := map[string]any{}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		section, ok := v.(map[string]any)
		if !ok {
			if v != nil {
				out[path] = v
			}
			return
		}
		for name, child := range section {
			walk(strings.TrimPrefix(path+"."+name, "."), child)
		}
	}
	walk("", root)
	return out, nil
}

// plain is value as YAML reads it back.
func plain(value any) any {
	list, ok := value.([]string)
	if !ok {
		return value
	}
	items := make([]any, len(list))
	for i, item := range list {
		items[i] = item
	}
	return items
}

// editLines is edit without its check.
func editLines(original []byte, key repoconfig.Key, value any) ([]byte, error) {
	names := key.Segments()
	var written string
	if value != nil {
		var err error
		if written, err = oneLine(value); err != nil {
			return nil, err
		}
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(original, &doc); err != nil {
		return nil, fmt.Errorf("it isn't valid YAML: %w", err)
	}
	if len(doc.Content) == 0 { // empty, or comments only
		if value == nil {
			return original, nil
		}
		if len(bytes.TrimSpace(original)) == 0 {
			original = []byte("# This repo's anfra settings: committed, and free of credentials.\n")
		}
		return insertAfter(original, lineCount(original), block("", names, written)), nil
	}
	section := doc.Content[0]
	if section.Kind != yaml.MappingNode || section.Style&yaml.FlowStyle != 0 || section.Column != 1 {
		return nil, errors.New("its top level isn't a YAML mapping written one key per line")
	}
	var at *yaml.Node // section's key
	for i, name := range names {
		k, v := entry(section, name)
		switch {
		case k == nil && value == nil:
			return original, nil // unset already
		case k == nil && at == nil:
			return insertAfter(original, lineCount(original), block("", names, written)), nil
		case k == nil:
			indent := strings.Repeat(" ", section.Content[0].Column-1)
			return insertAfter(original, at.Line, block(indent, names[i:], written)), nil
		case i == len(names)-1:
			if value == nil {
				return removeEntry(original, k, v)
			}
			return setValue(original, k, v, value, written)
		case isEmpty(v) && value == nil:
			return original, nil
		case isEmpty(v):
			return insertAfter(original, k.Line, block(strings.Repeat(" ", k.Column+1), names[i+1:], written)), nil
		case v.Kind != yaml.MappingNode || v.Style&yaml.FlowStyle != 0:
			return nil, fmt.Errorf("%s isn't a YAML mapping written one key per line", strings.Join(names[:i+1], "."))
		}
		section, at = v, k
	}
	return nil, errors.New("the key has no name") // Segments always gives one
}

// setValue is src with v, the value of the key k, replaced.
func setValue(src []byte, k, v *yaml.Node, value any, written string) ([]byte, error) {
	list, isList := value.([]string)
	if v.Kind == yaml.SequenceNode && v.Style&yaml.FlowStyle == 0 {
		if !isList {
			return nil, fmt.Errorf("%s is a list", k.Value)
		}
		if edited, ok := editItems(src, v, list); ok {
			return edited, nil
		}
		// The items are in another order: the list is written anew, on the key's line.
		src = removeLines(src, k.Line+1, lastLine(v))
		return insertValue(src, k, written)
	}
	if isEmpty(v) {
		return insertValue(src, k, written)
	}
	start, end, err := valueSpan(src, v)
	if err != nil {
		return nil, err
	}
	return bytes.Join([][]byte{src[:start], []byte(written), src[end:]}, nil), nil
}

// insertValue puts a value after the key k, which has none.
func insertValue(src []byte, k *yaml.Node, written string) ([]byte, error) {
	_, end, err := scalarSpan(src, k)
	if err != nil {
		return nil, err
	}
	colon := bytes.IndexByte(src[end:], ':')
	if colon < 0 {
		return nil, fmt.Errorf("%s has no colon after it", k.Value)
	}
	end += colon + 1
	return bytes.Join([][]byte{src[:end], []byte(" " + written), src[end:]}, nil), nil
}

// editItems is src with the block list v holding want: the lines of the items
// that go are removed, and the new items follow the last one. Not ok when the
// items that stay are in another order.
func editItems(src []byte, v *yaml.Node, want []string) (edited []byte, ok bool) {
	var stay []string
	var gone []int
	for _, item := range v.Content {
		if item.Kind != yaml.ScalarNode {
			return nil, false
		}
		if slices.Contains(want, item.Value) {
			stay = append(stay, item.Value)
		} else {
			gone = append(gone, item.Line)
		}
	}
	if len(stay) > len(want) || !slices.Equal(stay, want[:len(stay)]) {
		return nil, false
	}
	var added strings.Builder
	for _, item := range want[len(stay):] {
		written, err := oneLine(item)
		if err != nil {
			return nil, false
		}
		added.WriteString(strings.Repeat(" ", v.Column-1) + "- " + written + "\n")
	}
	edited = src
	if added.Len() > 0 {
		edited = insertAfter(edited, lastLine(v), added.String())
	}
	for _, line := range slices.Backward(gone) {
		edited = removeLines(edited, line, line)
	}
	return edited, true
}

// removeEntry is src without the key k and its value v.
func removeEntry(src []byte, k, v *yaml.Node) ([]byte, error) {
	if v.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		return nil, fmt.Errorf("the value of %s spans several lines", k.Value)
	}
	return removeLines(src, k.Line, max(k.Line, lastLine(v))), nil
}

// lastLine is the line the last of n's nodes starts on.
func lastLine(n *yaml.Node) int {
	last := n.Line
	for _, child := range n.Content {
		last = max(last, lastLine(child))
	}
	return last
}

// isEmpty reports whether nothing is written for a value.
func isEmpty(v *yaml.Node) bool {
	return v.Kind == yaml.ScalarNode && v.Tag == "!!null" && v.Value == ""
}

// entry is the key name in the mapping m, and its value, or nil.
func entry(m *yaml.Node, name string) (k, v *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if k := m.Content[i]; k.Kind == yaml.ScalarNode && k.Value == name {
			return k, m.Content[i+1]
		}
	}
	return nil, nil
}

// block is names nested, a line each from indent on, the last one set to written.
func block(indent string, names []string, written string) string {
	var b strings.Builder
	for i, name := range names {
		b.WriteString(indent + strings.Repeat("  ", i) + name + ":")
		if i == len(names)-1 {
			b.WriteString(" " + written)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// oneLine is value as YAML writes it on one line.
func oneLine(value any) (string, error) {
	var n yaml.Node
	if err := n.Encode(value); err != nil {
		return "", err
	}
	if n.Kind == yaml.SequenceNode {
		n.Style = yaml.FlowStyle
	}
	b, err := yaml.Marshal(&n)
	if err != nil {
		return "", err
	}
	written := strings.TrimSuffix(string(b), "\n")
	if strings.Contains(written, "\n") {
		return "", errors.New("the value spans several lines")
	}
	return written, nil
}

func lineCount(src []byte) int { return len(splitLines(src)) }

// splitLines is src's lines, each with its ending.
func splitLines(src []byte) [][]byte {
	lines := bytes.SplitAfter(src, []byte("\n"))
	if len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// insertAfter is src with text after line n, 1-based. On Windows, in src's line
// ending: a file saved there with CRLF stays CRLF.
func insertAfter(src []byte, n int, text string) []byte {
	nl := "\n"
	if lf := bytes.Count(src, []byte("\n")); runtime.GOOS == "windows" && lf > 0 && bytes.Count(src, []byte("\r\n")) == lf {
		nl = "\r\n"
	}
	lines := splitLines(src)
	before := bytes.Join(lines[:n], nil)
	if len(before) > 0 && !bytes.HasSuffix(before, []byte("\n")) {
		before = append(before, nl...)
	}
	return bytes.Join([][]byte{before, []byte(strings.ReplaceAll(text, "\n", nl)), bytes.Join(lines[n:], nil)}, nil)
}

// removeLines is src without its lines from first to last, 1-based.
func removeLines(src []byte, first, last int) []byte {
	return bytes.Join(slices.Delete(splitLines(src), first-1, last), nil)
}

// valueSpan is where v, a value on one line, is in src: a scalar, or a list in
// brackets.
func valueSpan(src []byte, v *yaml.Node) (start, end int, err error) {
	switch {
	case v.Kind == yaml.ScalarNode && v.Style&(yaml.LiteralStyle|yaml.FoldedStyle) == 0:
		return scalarSpan(src, v)
	case v.Kind != yaml.SequenceNode:
		return 0, 0, errors.New("its value isn't on one line")
	}
	if start, err = offset(src, v); err != nil {
		return 0, 0, err
	}
	end = start + 1
	for _, item := range v.Content {
		if _, end, err = scalarSpan(src, item); err != nil {
			return 0, 0, err
		}
	}
	// What follows the last item is spaces, a comma or neither, and the bracket.
	rest := bytes.TrimLeft(src[end:], " ,")
	if !bytes.HasPrefix(rest, []byte("]")) {
		return 0, 0, errors.New("its list isn't on one line")
	}
	return start, len(src) - len(rest) + 1, nil
}

// scalarSpan is where n, a one-line scalar, is in src: its bytes, quotes
// included. The end is found by scanning, as the source spelling may differ from
// the value (escapes, quotes).
func scalarSpan(src []byte, n *yaml.Node) (start, end int, err error) {
	if start, err = offset(src, n); err != nil {
		return 0, 0, err
	}
	lineEnd := len(src)
	if i := bytes.IndexByte(src[start:], '\n'); i >= 0 {
		lineEnd = start + i
	}
	rest := src[start:lineEnd]
	switch n.Style {
	case yaml.DoubleQuotedStyle:
		for i := 1; i < len(rest); i++ {
			switch rest[i] {
			case '\\':
				i++
			case '"':
				return start, start + i + 1, nil
			}
		}
	case yaml.SingleQuotedStyle:
		for i := 1; i < len(rest); i++ {
			if rest[i] == '\'' {
				if i+1 < len(rest) && rest[i+1] == '\'' {
					i++
					continue
				}
				return start, start + i + 1, nil
			}
		}
	case 0: // plain: its spelling is its value, on one line
		if bytes.HasPrefix(rest, []byte(n.Value)) {
			return start, start + len(n.Value), nil
		}
	}
	return 0, 0, errors.New("its value does not end on its line")
}

// offset is where n starts in src. yaml.v3 gives a node's line and column,
// 1-based, the column counted in characters.
func offset(src []byte, n *yaml.Node) (int, error) {
	start := 0
	for line := 1; line < n.Line; line++ {
		i := bytes.IndexByte(src[start:], '\n')
		if i < 0 {
			return 0, errors.New("its position is past the end of the file")
		}
		start += i + 1
	}
	for col := 1; col < n.Column; col++ {
		_, size := utf8.DecodeRune(src[start:])
		if size == 0 || src[start] == '\n' {
			return 0, errors.New("its position is past the end of its line")
		}
		start += size
	}
	return start, nil
}

// replaceFile writes content to path as git writes its config: into path.lock,
// created exclusively, then renamed over path, keeping its mode.
func replaceFile(path string, content []byte) error {
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // G301: a repo's config folder, committed
		return err
	}
	lock := path + ".lock"
	f, err := os.OpenFile(lock, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("can't change %s, because it's locked (%s). Another anfra may be changing it, so try again in a moment", path, lock)
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		_ = os.Remove(lock)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(lock)
		return err
	}
	if err := robustio.Rename(lock, path); err != nil {
		_ = os.Remove(lock)
		return err
	}
	return nil
}
