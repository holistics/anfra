package templates

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// fileKind is what a template's file is, by its path: what limits its size.
type fileKind int

const (
	appFile fileKind = iota + 1
	amlFile
	duckdbFile
	manifestKind
	// otherFile is a template's data_sources.yml.
	otherFile
	// previewKind is the picture a gallery shows of a template, which no part
	// installs.
	previewKind
)

// kindOf is the kind of p, a path within a template, or 0 when a template
// can't hold it. A template holds only what its parts install, its manifest
// and the gallery's preview, so nothing else it ships can reach a repo.
func kindOf(p string) fileKind {
	dir, name := path.Split(p)
	switch {
	case p == manifestFile:
		return manifestKind
	case p == DataSourcesFile:
		return otherFile
	case p == previewFile:
		return previewKind
	case dir == appsDir && strings.HasSuffix(name, ".html"):
		return appFile
	case dir == dataDir && strings.HasSuffix(name, ".duckdb"):
		return duckdbFile
	case modeling(p) && strings.HasSuffix(name, ".aml"):
		return amlFile
	}
	return 0
}

const previewFile = "preview.png"

const (
	maxSegment = 255
	maxPath    = 1024
)

// checkPath refuses p as a path of a template's file: a path no part
// installs, or one a file system could read as another path. Its folders may
// not start with a dot, so no part can write a .git folder.
func checkPath(p string) error {
	if kindOf(p) == 0 {
		return fmt.Errorf("the template holds %q, and a template holds only apps/*.html, models/**.aml, datasets/**.aml, example-data/*.duckdb, %s, %s and %s", p, DataSourcesFile, manifestFile, previewFile)
	}
	if problem := pathProblem(p); problem != "" {
		return fmt.Errorf("the template holds %q, %s", p, problem)
	}
	if p != DataSourcesFile && dotted(p) {
		return fmt.Errorf("the template holds %q, in a folder whose name starts with a dot", p)
	}
	return nil
}

// pathProblem is what makes p, a slash-separated path, unsafe to write on some
// file system, or "".
func pathProblem(p string) string {
	switch {
	case !utf8.ValidString(p):
		return "which isn't UTF-8"
	case len(p) > maxPath:
		return fmt.Sprintf("a path over %d bytes", maxPath)
	case p == "" || path.Clean(p) != p || strings.HasPrefix(p, "/"):
		return "which isn't a plain relative path"
	}
	for _, seg := range strings.Split(p, "/") {
		switch {
		case seg == "." || seg == "..":
			return "which isn't a plain relative path"
		case len(seg) > maxSegment:
			return fmt.Sprintf("a name over %d bytes", maxSegment)
		case strings.ContainsAny(seg, `\:`):
			return `with a \ or a :, which Windows reads as another path`
		case strings.ContainsFunc(seg, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }):
			return "with a control character"
		case strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " "):
			return "with a name that ends in a dot or a space, which Windows drops"
		case reserved(seg):
			return "with a name Windows reserves for a device"
		case seg == "node_modules":
			return "in a node_modules folder"
		}
	}
	return ""
}

// reserved reports whether seg is a device name on Windows, with any
// extension: con, con.aml, LPT1.
func reserved(seg string) bool {
	base, _, _ := strings.Cut(strings.ToLower(seg), ".")
	base = strings.TrimRight(base, " ")
	switch base {
	case "con", "prn", "aux", "nul", "conin$", "conout$":
		return true
	}
	prefix, digit := base[:min(3, len(base))], base[min(3, len(base)):]
	return (prefix == "com" || prefix == "lpt") && utf8.RuneCountInString(digit) == 1 && strings.ContainsAny(digit, "0123456789¹²³")
}

var folder = cases.Fold()

// sameName is p as a file system that ignores case and Unicode normalization
// names it.
func sameName(p string) string {
	return folder.String(norm.NFC.String(p))
}

// checkFiles refuses files, a template's, when one's path can't be installed
// (checkPath) or two name the same file on a file system that ignores case or
// Unicode normalization.
func checkFiles(files map[string][]byte) error {
	if len(files) > limits.entries {
		return fmt.Errorf("the template holds over %d files", limits.entries)
	}
	var errs []error
	for _, f := range fileProblems(files) {
		errs = append(errs, f.err)
	}
	return errors.Join(errs...)
}

// fileProblem is why a template can't hold its file at path.
type fileProblem struct {
	path string
	err  error
}

// fileProblems are what checkFiles refuses in files, file by file, in order of
// path.
func fileProblems(files map[string][]byte) []fileProblem {
	seen := map[string]string{}
	var out []fileProblem
	for _, p := range slices.Sorted(maps.Keys(files)) {
		if err := checkPath(p); err != nil {
			out = append(out, fileProblem{p, err})
			continue
		}
		if other, ok := seen[sameName(p)]; ok {
			out = append(out, fileProblem{p, fmt.Errorf("the template holds %q and %q, which some file systems take for the same name", other, p)})
		}
		seen[sameName(p)] = p
		if max := limits.file(p); len(files[p]) > max {
			out = append(out, fileProblem{p, fmt.Errorf("the template's %s is over %d bytes", p, max)})
		}
	}
	return out
}

// checkFolder refuses folder as where an install's apps go: it must be apps
// or a folder under it.
func checkFolder(folder string) error {
	if folder != strings.TrimSuffix(appsDir, "/") && !strings.HasPrefix(folder, appsDir) {
		return fmt.Errorf("an install's apps go in apps/ or a folder under it, not %q", folder)
	}
	if problem := pathProblem(folder); problem != "" || dotted(folder) {
		return fmt.Errorf("an install's apps go in apps/ or a folder under it, and %q is a path %s", folder, cmp.Or(problem, "with a folder whose name starts with a dot"))
	}
	return nil
}

// dotted reports whether a name in p starts with a dot.
func dotted(p string) bool {
	return slices.ContainsFunc(strings.Split(p, "/"), func(seg string) bool { return strings.HasPrefix(seg, ".") })
}
