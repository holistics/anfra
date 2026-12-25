package appdeclaration

import "github.com/holistics/anfra/shared/repoformat"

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
		switch runs, module := s.Runs(); {
		case module:
			modules = append(modules, script{source: s.Source, line: s.Line, module: true})
		case runs:
			scripts = append(scripts, script{source: s.Source, line: s.Line})
		}
	}
	return append(scripts, modules...)
}
