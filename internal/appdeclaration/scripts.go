package appdeclaration

import (
	"strings"

	"github.com/holistics/anfra/shared/repoformat"
)

// script is a step of loading a definition: an inline script to run, or an app declaration, which
// is added to the document for the scripts after it to find (Anfra.loadApp()).
type script struct {
	source string
	line   int
	module bool
	// declares: source is an app declaration's text, and nothing runs.
	declares bool
}

// scriptsOf is what a browser does with a definition's scripts, in its order: it runs the inline
// classic scripts and adds the app declarations in document order, then runs the inline module
// scripts. A script with src is never fetched, and any other data block
// (type="application/json") isn't a script that runs.
func scriptsOf(definition []byte) []script {
	var scripts, modules []script
	for _, s := range repoformat.AppScripts(definition) {
		if text, ok := s.AppDeclarationText(); ok {
			scripts = append(scripts, script{source: text, line: s.Line, declares: true})
			continue
		}
		switch runs, module := runnable(s.Attrs); {
		case module:
			modules = append(modules, script{source: s.Source, line: s.Line, module: true})
		case runs:
			scripts = append(scripts, script{source: s.Source, line: s.Line})
		}
	}
	return append(scripts, modules...)
}

// runnable is whether a browser runs the inline script a <script> tag with attrs starts, and
// whether it runs as a module.
func runnable(attrs map[string]string) (runs, module bool) {
	if _, src := attrs["src"]; src {
		return false, false
	}
	switch kind := strings.ToLower(strings.TrimSpace(attrs["type"])); {
	case kind == "module":
		return true, true
	case kind == "" || javaScriptTypes[kind]:
		_, nomodule := attrs["nomodule"]
		return !nomodule, false
	}
	return false, false
}

// javaScriptTypes are the type values a browser runs as a classic script (the HTML standard's
// JavaScript MIME type essence matches).
var javaScriptTypes = map[string]bool{
	"application/ecmascript": true, "application/javascript": true, "application/x-ecmascript": true,
	"application/x-javascript": true, "text/ecmascript": true, "text/javascript": true,
	"text/javascript1.0": true, "text/javascript1.1": true, "text/javascript1.2": true,
	"text/javascript1.3": true, "text/javascript1.4": true, "text/javascript1.5": true,
	"text/jscript": true, "text/livescript": true, "text/x-ecmascript": true, "text/x-javascript": true,
}
