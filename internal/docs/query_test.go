package docs

import (
	"reflect"
	"testing"
)

func phraseKeys(phrases []phrase) []string {
	var keys []string
	for _, p := range phrases {
		keys = append(keys, p.key())
	}
	return keys
}

func TestParseQuery(t *testing.T) {
	tests := []struct {
		query                        string
		optional, required, excluded []string
	}{
		{query: "running total by month", optional: []string{"run", "total", "month"}},
		{query: "running_total orders.amount ERR-104", optional: []string{"run total", "order amount", "err 104"}},
		{query: `"keep_filters" rank`, optional: []string{"rank"}, required: []string{"keep filter"}},
		{query: "rank -dense -dense_rank", optional: []string{"rank"}, excluded: []string{"dens", "dens rank"}},
		{query: "where in", optional: []string{"where", "in"}},
		{query: "filter where", optional: []string{"filter"}},
		{query: "rank rank ranks", optional: []string{"rank"}},
		{query: "-rank", excluded: []string{"rank"}},
		{query: `  "unclosed phrase`, required: []string{"unclos phrase"}},
	}
	for _, tt := range tests {
		q := index{}.parseQuery(tt.query)
		got := [3][]string{phraseKeys(q.optional), phraseKeys(q.required), phraseKeys(q.excluded)}
		want := [3][]string{tt.optional, tt.required, tt.excluded}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("parseQuery(%q): optional, required, excluded = %q, want %q", tt.query, got, want)
		}
	}
}

func TestCorrections(t *testing.T) {
	ix := index{words: map[string]int32{
		"running": 10, "total": 8, "rank": 5, "ranks": 2, "dense": 3, "percentage": 1,
		"care": 5, "card": 3, "carp": 2, "cart": 1, "core": 9,
	}}
	tests := []struct {
		word string
		want []string
	}{
		{"runnign", []string{"running"}},
		{"rnak", []string{"rank"}},                 // a swap is one edit
		{"pecrentgae", []string{"percentage"}},     // 8 letters or more may take 2 edits
		{"carx", []string{"care", "card", "carp"}}, // the 3 most frequent
		{"rank", nil},   // in the docs
		{"rnk", nil},    // under 4 letters
		{"zzzzzz", nil}, // nothing near it
		{"2024", nil},   // no letters
	}
	for _, tt := range tests {
		if got := ix.corrections(tt.word); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("corrections(%q) = %q, want %q", tt.word, got, tt.want)
		}
	}

	// A misspelt word in a name is corrected in its phrase, and a quoted or
	// excluded word never is.
	q := ix.parseQuery(`runnign_total "runnign" -rnak`)
	got := [3][]string{phraseKeys(q.optional), phraseKeys(q.required), phraseKeys(q.excluded)}
	want := [3][]string{{"run total"}, {"runnign"}, {"rnak"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("optional, required, excluded = %q, want %q", got, want)
	}
}

func TestEditDistance(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"rank", "rank", 0},
		{"rnak", "rank", 1},
		{"runnign", "running", 1},
		{"kitten", "sitting", 3},
		{"", "abc", 3},
	}
	for _, tt := range tests {
		if got := editDistance([]rune(tt.a), []rune(tt.b)); got != tt.want {
			t.Errorf("editDistance(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}
