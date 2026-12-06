package docs

import "strconv"

// Sizes, in tokens. A token is estimated as 4 bytes.
const (
	bytesPerToken = 4
	// A section over this size that has h3s is cut at each h3.
	sectionCutTokens = 600
	// A chunk over this size is split into parts, at the best cut point
	// before this size.
	chunkMaxTokens = 1200
	// A page's first chunk under this size joins the chunk after it, and so
	// does the last part of a split chunk join the part before it.
	chunkMinTokens = 80
	// Cut points further back than this from where a chunk reaches its
	// maximum size score less.
	cutWindowTokens = 200
)

// Chunks cuts a page's markdown into chunks, in order, without overlap:
//
//  1. The text before the first h2 is the chunk "top".
//  2. Each h2 section is a chunk, with its h3s and below.
//  3. A section over about 600 tokens that has h3s is cut at each h3. The
//     text before the first h3 keeps the section's anchor.
//  4. A chunk still over about 1,200 tokens splits at its best cut point
//     before that size: an h3, a lower heading, a blank line or a line end,
//     and never inside a code fence. Its later parts are "<anchor>~2" and so
//     on. A last part under about 80 tokens joins the part before it.
//  5. A short section stays a chunk of its own.
//  6. A page's first chunk under about 80 tokens joins the chunk after it.
func Chunks(text string) []Chunk {
	lines := scanLines(text)
	headings := Headings(text)

	var pieces []piece
	for _, section := range sections(text, headings) {
		for _, p := range cutAtH3s(section, headings) {
			pieces = append(pieces, splitLong(p, lines)...)
		}
	}
	if len(pieces) > 1 && sizeInTokens(pieces[0].start, pieces[0].end) < chunkMinTokens {
		first := pieces[0]
		pieces = pieces[1:]
		pieces[0].start = first.start
		pieces[0].joined = append(append(first.joined, first.anchor), pieces[0].joined...)
	}

	chunks := make([]Chunk, len(pieces))
	for i, p := range pieces {
		chunks[i] = Chunk{
			Anchor:   p.anchor,
			Headings: p.headings,
			Level:    p.level,
			Start:    p.start,
			End:      p.end,
			Tokens:   sizeInTokens(p.start, p.end),
			Joined:   p.joined,
		}
		for _, h := range headings {
			if h.Start >= p.start && h.Start < p.end && h.Start != p.heading {
				chunks[i].Subheadings = append(chunks[i].Subheadings, h)
			}
		}
	}
	return chunks
}

// piece is a chunk while Chunks cuts it.
type piece struct {
	anchor     string
	headings   []string
	level      int
	start, end int
	// heading is the offset of the chunk's own heading, or -1 if it has none.
	heading int
	joined  []string
}

func sizeInTokens(start, end int) int { return (end - start) / bytesPerToken }

// sections returns the page's "top" and its h2 sections. An h1 in the text
// starts a section as an h2 does, though the title should be a page's only h1.
func sections(text string, headings []Heading) []piece {
	top := piece{anchor: "top", headings: []string{}, end: len(text), heading: -1}
	var out []piece
	for _, h := range headings {
		if h.Level > 2 {
			continue
		}
		if len(out) == 0 {
			top.end = h.Start
		} else {
			out[len(out)-1].end = h.Start
		}
		out = append(out, piece{anchor: h.Anchor, headings: []string{h.Text}, level: h.Level, start: h.Start, end: len(text), heading: h.Start})
	}
	return append([]piece{top}, out...)
}

// cutAtH3s cuts a long section at each of its h3s.
func cutAtH3s(section piece, headings []Heading) []piece {
	if sizeInTokens(section.start, section.end) <= sectionCutTokens {
		return []piece{section}
	}
	out := []piece{section}
	for _, h := range headings {
		if h.Level != 3 || h.Start < section.start || h.Start >= section.end {
			continue
		}
		out[len(out)-1].end = h.Start
		out = append(out, piece{
			anchor:   h.Anchor,
			headings: append(append([]string{}, section.headings...), h.Text),
			level:    3,
			start:    h.Start,
			end:      section.end,
			heading:  h.Start,
		})
	}
	return out
}

// splitLong splits a chunk over the maximum size into parts.
func splitLong(p piece, lines []line) []piece {
	parts := []piece{p}
	for n := 2; ; n++ {
		last := &parts[len(parts)-1]
		if sizeInTokens(last.start, last.end) <= chunkMaxTokens {
			break
		}
		cut := bestCut(*last, lines)
		if cut < 0 {
			break
		}
		next := piece{anchor: p.anchor + "~" + strconv.Itoa(n), headings: p.headings, level: p.level, start: cut, end: last.end, heading: -1}
		last.end = cut
		parts = append(parts, next)
	}
	if n := len(parts); n > 1 && sizeInTokens(parts[n-1].start, parts[n-1].end) < chunkMinTokens {
		parts[n-2].end = parts[n-1].end
		parts = parts[:n-1]
	}
	return parts
}

// bestCut returns where to end a chunk that's too long: the start of the line
// with the best score up to the maximum size. A heading scores highest, then a
// line after a blank line, then any line. A line scores less the further back
// it is from the maximum size. A line inside a code fence can't start a chunk.
// If no line before the maximum size can, the first line after it that can is
// the cut. It returns -1 if there's no line to cut at.
func bestCut(p piece, lines []line) int {
	limit := p.start + chunkMaxTokens*bytesPerToken
	window := float64(cutWindowTokens * bytesPerToken)
	best, bestScore := -1, 0.0
	for i, l := range lines {
		if l.start <= p.start || l.start >= p.end || l.insideFence {
			continue
		}
		if l.start > limit {
			if best < 0 {
				return l.start
			}
			break
		}
		if sizeInTokens(p.start, l.start) < chunkMinTokens {
			continue
		}
		score := 1.0
		switch {
		case l.level >= 3:
			score = float64(110 - 10*l.level) // h3 80, h4 70, h5 60, h6 50
		case i > 0 && lines[i-1].blank && !l.blank:
			score = 20
		}
		distance := min(float64(limit-l.start)/window, 1)
		score *= 1 - 0.7*distance*distance
		if score >= bestScore {
			best, bestScore = l.start, score
		}
	}
	return best
}
