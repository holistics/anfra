package templates

import (
	"slices"
	"strings"
	"unicode"
)

// samePhrase reports whether a and b, a name or a label each, say the same
// once case, underscores and plurals are set aside: order_count, OrderCount
// and "Order counts" are the same.
func samePhrase(a, b string) bool {
	aw, bw := words(a), words(b)
	return len(aw) > 0 && slices.EqualFunc(aw, bw, func(x, y string) bool { return singular(x) == singular(y) })
}

// singular is w without an English plural's ending: statuses is status,
// categories is category, orders is order. A word in -ss or -us is singular.
func singular(w string) string {
	switch {
	case strings.HasSuffix(w, "ies") && len(w) > 3:
		return w[:len(w)-3] + "y"
	case strings.HasSuffix(w, "sses"), strings.HasSuffix(w, "uses"), strings.HasSuffix(w, "xes"), strings.HasSuffix(w, "ches"), strings.HasSuffix(w, "shes"):
		return w[:len(w)-2]
	case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us"):
		return w[:len(w)-1]
	}
	return w
}

// words are s's words, lowercase: camelCase and snake_case split.
func words(s string) []string {
	var out []string
	var w []rune
	flush := func() {
		if len(w) > 0 {
			out = append(out, strings.ToLower(string(w)))
			w = w[:0]
		}
	}
	runes := []rune(s)
	for i, r := range runes {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
			continue
		case i > 0 && unicode.IsUpper(r) && unicode.IsLower(runes[i-1]),
			i > 0 && unicode.IsDigit(r) != unicode.IsDigit(runes[i-1]):
			flush()
		}
		w = append(w, r)
	}
	flush()
	return out
}
