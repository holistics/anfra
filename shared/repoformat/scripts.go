package repoformat

import (
	"bytes"

	"golang.org/x/net/html"
)

// AppScript is a <script> of a Data App definition: its attributes, by lowercase name, what's
// between its tags as the file has it, and the line that starts on.
type AppScript struct {
	Attrs  map[string]string
	Source string
	Line   int
}

// AppScripts is a definition's scripts in document order, as a browser's document has them: not
// those in a <template> or a comment.
func AppScripts(content []byte) []AppScript {
	var scripts []AppScript
	z := html.NewTokenizer(bytes.NewReader(content))
	line, templates := 1, 0
	var open *AppScript
	for {
		tt := z.Next()
		if tt == html.ErrorToken { // the end: it reads from memory
			return scripts
		}
		raw := z.Raw()
		at := line
		line += bytes.Count(raw, []byte("\n"))
		switch tt {
		// A browser reads <script/> and <template/> as opening tags.
		case html.StartTagToken, html.SelfClosingTagToken:
			name, more := z.TagName()
			switch string(name) {
			case "template":
				templates++
			case "script":
				open = &AppScript{Attrs: map[string]string{}, Line: line}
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
				open.Source, open.Line = string(raw), at
			}
		case html.EndTagToken:
			switch name, _ := z.TagName(); string(name) {
			case "template":
				templates = max(0, templates-1)
			case "script":
				if open != nil && templates == 0 {
					scripts = append(scripts, *open)
				}
				open = nil
			}
		}
	}
}
