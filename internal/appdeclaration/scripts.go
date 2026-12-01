package appdeclaration

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
)

// script is one of a definition's inline scripts: its source, the line it starts on, and whether
// it is a module.
type script struct {
	source string
	line   int
	module bool
}

// scriptsOf is what a browser runs of a definition, in the order it runs them: its inline classic
// scripts in document order, then its inline module scripts. A script with src is never fetched,
// and a data block (type="application/json") or a template's script isn't a script that runs.
func scriptsOf(definition []byte) []script {
	var classic, modules []script
	z := html.NewTokenizer(bytes.NewReader(definition))
	line, templates := 1, 0
	var open *script
	for {
		tt := z.Next()
		if tt == html.ErrorToken { // the end: it reads from memory
			return append(classic, modules...)
		}
		raw := z.Raw()
		at := line
		line += bytes.Count(raw, []byte("\n"))
		switch tt {
		case html.StartTagToken:
			name, more := z.TagName()
			attrs := map[string]string{}
			for more {
				var k, v []byte
				k, v, more = z.TagAttr()
				attrs[string(k)] = string(v)
			}
			switch string(name) {
			case "template":
				templates++
			case "script":
				open = runnable(attrs, templates > 0)
			}
		case html.TextToken:
			if open != nil {
				open.source, open.line = string(raw), at
			}
		case html.EndTagToken:
			switch name, _ := z.TagName(); string(name) {
			case "template":
				templates = max(0, templates-1)
			case "script":
				if open != nil {
					if open.module {
						modules = append(modules, *open)
					} else {
						classic = append(classic, *open)
					}
				}
				open = nil
			}
		}
	}
}

// runnable is the script a <script> tag with attrs starts, or nil when a browser runs none.
func runnable(attrs map[string]string, inTemplate bool) *script {
	if _, src := attrs["src"]; src || inTemplate {
		return nil
	}
	switch kind := strings.ToLower(strings.TrimSpace(attrs["type"])); {
	case kind == "module":
		return &script{line: 1, module: true}
	case kind == "" || javaScriptTypes[kind]:
		if _, ok := attrs["nomodule"]; ok {
			return nil
		}
		return &script{line: 1}
	}
	return nil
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
