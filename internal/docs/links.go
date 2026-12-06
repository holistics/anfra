package docs

import "regexp"

// Link is a link in a page's markdown to a docs id, such as
// amql:/reference/aql/functions/time/running_total#syntax.
type Link struct {
	// Target is the id the link points to, with its anchor if it has one.
	Target string
	// Start is the link target's offset in the page's text.
	Start int
}

// linkTarget matches a link to a docs id: an inline link, "[text](amql:/…)",
// an autolink, "<amql:/…>", or a link reference definition, "[ref]: amql:/…".
var linkTarget = regexp.MustCompile(`\]\(\s*<?((?:amql|anfra|cli|sdk):[^)\s>]*)|<((?:amql|anfra|cli|sdk):[^>\s]*)>|^ {0,3}\[[^\]]+\]:\s*<?((?:amql|anfra|cli|sdk):[^\s>]+)`)

// Links returns the links to docs ids in a page's markdown, in order. Text in
// code fences has no links.
func Links(text string) []Link {
	var links []Link
	for _, l := range scanLines(text) {
		if l.code {
			continue
		}
		for _, m := range linkTarget.FindAllStringSubmatchIndex(text[l.start:l.end], -1) {
			for g := 2; g < len(m); g += 2 {
				if m[g] >= 0 {
					links = append(links, Link{Target: text[l.start+m[g] : l.start+m[g+1]], Start: l.start + m[g]})
				}
			}
		}
	}
	return links
}
