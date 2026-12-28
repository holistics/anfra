// Package templates keeps what an app installed from a template says about
// itself: which template it came from and how the template's names were mapped
// onto the repo's. It's a block in the app's own file, so whoever can't read the
// app can't read its mapping, and moving the app breaks nothing. anfra core owns
// the format, as it owns the repo format; anfra-cloud imports it.
//
// A block is a claim by whoever can edit the app. Decide no access from it.
package templates

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/repoformat"
)

// appBlockType is the type of the <script> an installed app has its block in.
const appBlockType = "application/anfra-template"

// AppBlock is what an app says of the install it came from.
type AppBlock struct {
	// Install is a random ID, the same in every app of one install. It isn't a
	// name: members who can't see each other's folders could pick the same one.
	Install string `json:"install"`
	// Parts are the parts of the template the install took, such as "apps".
	Parts []string `json:"parts,omitempty"`
	Provenance
}

// Provenance is where a file installed from a template came from.
type Provenance struct {
	// Template is the template's ID, owner/repo[/path], or a LocalTemplate, which
	// has no Version or Commit.
	Template string `json:"template"`
	Version  string `json:"version,omitempty"`
	Commit   string `json:"commit,omitempty"`
	// File is the file's path in the template, such as apps/overview.html.
	File string `json:"file"`
	// Hash is the Hash of the file as it was installed.
	Hash    string  `json:"hash"`
	Mapping Mapping `json:"mapping,omitempty"`
}

// Mapping is what the names a file uses became, each by the template's name. A
// name left unmapped isn't in it.
type Mapping struct {
	Datasets map[string]string `json:"datasets,omitempty"`
	Models   map[string]string `json:"models,omitempty"`
	// Fields are by model.field, or a dataset-level name alone. Each became a
	// field's name or an AQL expression.
	Fields map[string]string `json:"fields,omitempty"`
	// Values are, by template field, the literals compared with it.
	Values map[string]map[string]string `json:"values,omitempty"`
	// Listed are the datasets picked for an explorer, which names none itself.
	Listed []string `json:"listed,omitempty"`
}

// ReadAppBlock reads the block in a Data App definition's text. It answers nil
// and no issue for an app that has none, and nil and the issue for one whose
// block can't be read, or that has a second. It ignores keys it doesn't know,
// which a newer anfra may have added.
func ReadAppBlock(content []byte) (*AppBlock, *repoformat.AppIssue) {
	script, issue := findAppBlock(content)
	if script == nil {
		return nil, issue
	}
	var b AppBlock
	if err := jsonkit.Unmarshal([]byte(script.Source), &b); err != nil {
		return nil, jsonIssue(err, script)
	}
	if b.Install == "" || b.File == "" {
		return nil, unreadable(script.Line, `it needs both an "install" and a "file"`)
	}
	return &b, nil
}

// findAppBlock is the script content has its block in, or nil: it has none, or
// the issue says why no one script is its block.
func findAppBlock(content []byte) (*repoformat.AppScript, *repoformat.AppIssue) {
	// AppScripts leaves out a script that is never closed. Two end tags close one,
	// even when it opened a comment, and mean nothing after the end of any other.
	closed := slices.Concat(content, []byte("</script></script>"))
	var block *repoformat.AppScript
	for _, s := range repoformat.AppScripts(closed) {
		if !isAppBlock(s) {
			continue
		}
		if block != nil {
			return nil, &repoformat.AppIssue{Line: s.Line, Message: fmt.Sprintf("This is a second <script type=%q>, and an app has only one. Keep the one that anfra wrote when it installed the app, and remove the other. The first is on line %d", appBlockType, block.Line)}
		}
		if s.End > len(content) {
			return nil, unreadable(s.Line, "its script is never closed")
		}
		block = &s
	}
	return block, nil
}

func isAppBlock(s repoformat.AppScript) bool {
	return strings.EqualFold(strings.TrimSpace(s.Attrs["type"]), appBlockType)
}

func unreadable(line int, why string) *repoformat.AppIssue {
	return &repoformat.AppIssue{Line: line, Message: fmt.Sprintf("The app's <script type=%q> can't be read, because %s. It says which template the app was installed from. Restore it as anfra wrote it, or remove it if the app no longer needs it", appBlockType, why)}
}

// jsonIssue is why script's JSON can't be read, on the line where it goes wrong.
func jsonIssue(err error, script *repoformat.AppScript) *repoformat.AppIssue {
	offset, why := int64(0), err.Error()
	if e, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
		offset, why = e.ByteOffset, "it isn't valid JSON: "+strings.TrimPrefix(e.Err.Error(), "jsontext: ")
	} else if e, ok := errors.AsType[*jsonkit.SemanticError](err); ok {
		offset, why = e.ByteOffset, fmt.Sprintf("%q in it has the wrong type of value", e.JSONPointer)
	}
	before := script.Source[:min(int(offset), len(script.Source))]
	return unreadable(script.Line+strings.Count(before, "\n"), why)
}

// WithAppBlock is an app's content with b as its block: in place of the one it
// has, or else at the top of its <head>. Nothing else in it changes.
func WithAppBlock(content []byte, b AppBlock) ([]byte, error) {
	if err := b.check(); err != nil {
		return nil, fmt.Errorf("write the app's template block: %w", err)
	}
	old, issue := findAppBlock(content)
	if issue != nil {
		return nil, fmt.Errorf("write the app's template block: %s", issue)
	}
	text, err := jsonkit.MarshalIndent(b)
	if err != nil {
		return nil, fmt.Errorf("write the app's template block: %w", err)
	}
	// In JSON a "<" is only ever inside a string. Escaped, no name or value can end
	// the script or open a comment in it.
	script := fmt.Sprintf("<script type=%q>\n%s\n</script>", appBlockType, bytes.ReplaceAll(text, []byte("<"), []byte(`\u003c`)))
	var start, end int
	if old != nil {
		start, end = old.Start, old.End
	} else {
		start = headStart(content)
		end = start
		script = "\n" + script // withoutAppBlock takes it out again
	}
	if bytes.Contains(content, []byte("\r\n")) {
		script = strings.ReplaceAll(script, "\n", "\r\n")
	}
	return slices.Concat(content[:start], []byte(script), content[end:]), nil
}

var (
	templateRe = regexp.MustCompile(`^[\w.-]+(/[\w.-]+)+$`)
	localRe    = regexp.MustCompile(`^local:[^/\\:]+$`)
	wordRe     = regexp.MustCompile(`^[\w.+-]*$`)
	hashRe     = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// LocalTemplate is the Provenance.Template of an install from dir, a folder on
// disk: local: and the folder's own name. Whoever opens the app can read it, so
// it leaves out where the folder is.
func LocalTemplate(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return "local:" + filepath.Base(dir), nil
}

// parts are what a template can ship, as AppBlock.Parts names them.
var parts = []string{"apps", "modeling", "data"}

// check refuses a block that would hold a path on the installer's machine, or
// that couldn't be found or compared later.
func (b AppBlock) check() error {
	local := localRe.MatchString(b.Template)
	switch {
	case b.Install == "":
		return errors.New("it has no install ID")
	case !wordRe.MatchString(b.Install) || !wordRe.MatchString(b.Version) || !wordRe.MatchString(b.Commit):
		return errors.New("its install ID, version and commit can have only letters, digits and _.+-")
	case slices.ContainsFunc(b.Parts, func(p string) bool { return !slices.Contains(parts, p) }):
		return fmt.Errorf("its parts are %q, and a template's parts are %q", b.Parts, parts)
	case local && (b.Version != "" || b.Commit != ""):
		return errors.New("it has a version or a commit, which a template installed from a folder doesn't")
	case !local && (!templateRe.MatchString(b.Template) || !fs.ValidPath(b.Template)):
		return fmt.Errorf("%q isn't a template: write its ID, owner/repo[/path], or local: and the folder's name for one installed from a folder", b.Template)
	case !repoformat.DataApp(b.File) || !fs.ValidPath(b.File):
		return fmt.Errorf("%q isn't an app's path in a template, such as apps/overview.html", b.File)
	case !hashRe.MatchString(b.Hash):
		return fmt.Errorf("%q isn't the hash of a file", b.Hash)
	}
	return nil
}

// headStart is where content's <head> starts, after its tag. A page may leave
// the tag out: a script right after the doctype and <html> is in its head too.
func headStart(content []byte) int {
	at := 0
	if bytes.HasPrefix(content, []byte("\ufeff")) {
		at = len("\ufeff")
	}
	z := html.NewTokenizer(bytes.NewReader(content[at:]))
	for offset := at; ; {
		tt := z.Next()
		raw := z.Raw()
		offset += len(raw)
		switch tt {
		case html.CommentToken:
		case html.TextToken:
			if len(bytes.TrimSpace(raw)) > 0 {
				return at
			}
		case html.DoctypeToken:
			at = offset
		case html.StartTagToken, html.SelfClosingTagToken:
			switch name, _ := z.TagName(); string(name) {
			case "html":
				at = offset
			case "head":
				return offset
			default:
				return at
			}
		default:
			return at
		}
	}
}

// Hash is how a Provenance names a file's content, whether or not the file has a
// block and whichever line endings it was checked out with.
func Hash(content []byte) string {
	sum := sha256.Sum256(withoutAppBlock(content))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// withoutAppBlock is content with LF line endings, and without its block and the
// line break before it. A second block stays, as any other edit does.
func withoutAppBlock(content []byte) []byte {
	content = bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
	for _, s := range repoformat.AppScripts(content) {
		if isAppBlock(s) {
			return slices.Concat(bytes.TrimSuffix(content[:s.Start], []byte("\n")), content[s.End:])
		}
	}
	return content
}

// InstalledApp is an app of an install: the install's ID, and the app's file in
// the template.
type InstalledApp struct {
	Install, File string
}

// InstalledApps are the Data Apps among files, a repo's by path, that say they
// are each InstalledApp: their paths, in order. An app keeps its block when it's
// renamed, moved or edited, so this finds it wherever it is now. Several paths
// are copies, which nothing tells apart. An app whose block can't be read isn't
// found.
func InstalledApps(files map[string][]byte) map[InstalledApp][]string {
	apps := map[InstalledApp][]string{}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if !repoformat.DataApp(p) {
			continue
		}
		if b, _ := ReadAppBlock(files[p]); b != nil {
			app := InstalledApp{Install: b.Install, File: b.File}
			apps[app] = append(apps[app], p)
		}
	}
	return apps
}

// CheckApp is what's wrong with an app's block: that it can't be read, or that
// its mapping still has a name or value of the repo's that is nowhere else in the
// app, where whoever opens the app can read it. It looks for the text alone, so
// it misses one that is in the app for another reason.
func CheckApp(content []byte) []repoformat.AppIssue {
	b, issue := ReadAppBlock(content)
	if issue != nil {
		return []repoformat.AppIssue{*issue}
	}
	if b == nil {
		return nil
	}
	script, _ := findAppBlock(content)
	rest := newAppText(withoutAppBlock(content))
	var issues []repoformat.AppIssue
	check := func(section string, targets []string) {
		slices.Sort(targets)
		for _, target := range slices.Compact(targets) {
			if !rest.has(target) {
				issues = append(issues, repoformat.AppIssue{Line: script.Line, Message: fmt.Sprintf("The app's <script type=%q> still has %q under %q in its mapping, but the rest of the app no longer uses it. Whoever opens the app can read it there. If they shouldn't, remove it from the mapping", appBlockType, target, section)})
			}
		}
	}
	check("datasets", slices.Collect(maps.Values(b.Mapping.Datasets)))
	check("models", slices.Collect(maps.Values(b.Mapping.Models)))
	check("fields", slices.Collect(maps.Values(b.Mapping.Fields)))
	var values []string
	for _, mapped := range b.Mapping.Values {
		values = slices.AppendSeq(values, maps.Values(mapped))
	}
	check("values", values)
	check("listed", slices.Clone(b.Mapping.Listed))
	return issues
}

// appText is an app's text as written and with its HTML unescaped, each as it
// is and with its strings unescaped once and twice. AQL in a JSON or JavaScript
// string is escaped twice: as AQL, then as the string.
type appText [6]string

func newAppText(content []byte) appText {
	text := string(content)
	once := unescapeJSON(text)
	unescaped := html.UnescapeString(text)
	unescapedOnce := unescapeJSON(unescaped)
	return appText{text, once, unescapeJSON(once), unescaped, unescapedOnce, unescapeJSON(unescapedOnce)}
}

func (t appText) has(s string) bool {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return slices.ContainsFunc(t[:], func(text string) bool { return strings.Contains(text, s) })
}

var jsonEscapeRe = regexp.MustCompile(`(?s)(?:\\u[0-9a-fA-F]{4})+|\\.`)

// unescapeJSON undoes the escapes of JSON strings anywhere in text. AQL's and
// JavaScript's strings escape a quote and a backslash the same way.
func unescapeJSON(text string) string {
	return jsonEscapeRe.ReplaceAllStringFunc(text, func(escape string) string {
		var s string
		if err := jsonkit.Unmarshal([]byte(`"`+escape+`"`), &s); err != nil {
			return escape[1:] // such as \', which JSON doesn't have
		}
		return s
	})
}
