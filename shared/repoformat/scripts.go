package repoformat

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
)

// AppScript is a <script> of a Data App definition: its attributes, by lowercase name, what's
// between its tags as the file has it, and the line and the byte of the file that starts on. The
// whole element, tags included, is the definition's bytes from Start to End.
type AppScript struct {
	Attrs      map[string]string
	Source     string
	Line       int
	Offset     int
	Start, End int
}

// AppScripts is a definition's scripts in document order, as a browser's document has them: not
// those in a <template> or a comment.
func AppScripts(content []byte) []AppScript {
	var scripts []AppScript
	z := html.NewTokenizer(bytes.NewReader(content))
	line, offset, templates, foreign := 1, 0, 0, 0
	var open *AppScript
	for {
		tt := z.Next()
		if tt == html.ErrorToken { // the end: it reads from memory
			return scripts
		}
		raw := z.Raw()
		at, start := line, offset
		line += bytes.Count(raw, []byte("\n"))
		offset += len(raw)
		if tt == html.SelfClosingTagToken && foreign > 0 {
			// In an <svg> or a <math>, <title/> is a whole element, and no text follows it.
			z.NextIsNotRawText()
			continue
		}
		switch tt {
		// A browser reads <script/> and <template/> as opening tags.
		case html.StartTagToken, html.SelfClosingTagToken:
			name, more := z.TagName()
			switch string(name) {
			case "svg", "math":
				if tt == html.StartTagToken {
					foreign++
				}
			case "template":
				templates++
			case "script":
				open = &AppScript{Attrs: map[string]string{}, Line: line, Offset: offset, Start: start}
				for more {
					var k, v []byte
					k, v, more = z.TagAttr()
					if _, repeated := open.Attrs[string(k)]; !repeated {
						open.Attrs[string(k)] = string(v)
					}
				}
			}
		case html.TextToken:
			if open != nil {
				open.Source, open.Line, open.Offset = string(raw), at, start
			}
		case html.EndTagToken:
			switch name, _ := z.TagName(); string(name) {
			case "svg", "math":
				foreign = max(0, foreign-1)
			case "template":
				templates = max(0, templates-1)
			case "script":
				if open != nil && templates == 0 {
					open.End = offset
					scripts = append(scripts, *open)
				}
				open = nil
			}
		}
	}
}

// Runs is whether a browser runs s, an inline script, and whether it runs as a module: after the
// whole page is read.
func (s AppScript) Runs() (runs, module bool) {
	if _, src := s.Attrs["src"]; src {
		return false, false
	}
	switch kind := strings.ToLower(strings.TrimSpace(s.Attrs["type"])); {
	case kind == "module":
		return true, true
	case kind == "" || javaScriptTypes[kind]:
		_, nomodule := s.Attrs["nomodule"]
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
