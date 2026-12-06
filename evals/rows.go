package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// A date or a time, from a date or a datetime field: 2025-06-01,
// 2025-06-01T00:00:00Z or 2025-06-01 00:00:00.000000.
var dateLike = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}([ T].*)?$`)

// cell is a value of a result, normalized to compare across how queries
// write it.
type cell struct {
	isNum bool
	num   float64
	text  string
}

func normalize(v any) cell {
	if v == nil {
		return cell{text: "∅"}
	}
	s := fmt.Sprint(v)
	if dateLike.MatchString(s) {
		// A day is enough: every grain the tasks use is a day or coarser.
		return cell{text: s[:10]}
	}
	if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
		return cell{isNum: true, num: f}
	}
	return cell{text: s}
}

// scale is how a column of the expected rows may be written: as it is, or,
// for a share, as a percentage, rounded to one decimal place.
type scale struct {
	factor, tolerance float64
}

var (
	asIs       = scale{factor: 1, tolerance: 0.005}
	shareScale = []scale{{factor: 1, tolerance: 0.0005}, {factor: 100, tolerance: 0.05}}
)

func (s scale) equal(want, got cell) bool {
	if want.isNum != got.isNum {
		return false
	}
	if !want.isNum {
		return want.text == got.text
	}
	w := want.num * s.factor
	return math.Abs(w-got.num) <= math.Max(s.tolerance, 1e-6*math.Abs(w))
}

// sameRows reports whether got holds want's rows, and if not, why. got must
// have as many rows, and for each column of want, a column with the same
// values in the same rows. got may have more columns, and name them as it
// likes, because an agent names its aliases as it likes. The rows' order
// doesn't matter. With percent, a numeric column may be a percentage instead
// of a fraction.
func sameRows(want, got table, percent bool) (bool, string) {
	if len(got.Records) != len(want.Records) {
		return false, fmt.Sprintf("%d rows, want %d", len(got.Records), len(want.Records))
	}
	w, g := normalizeAll(want.Records), normalizeAll(got.Records)
	scales := []scale{asIs}
	if percent {
		scales = shareScale
	}
	cols := make([]column, len(want.Fields))
	if assign(w, g, scales, cols, 0) {
		return true, ""
	}
	return false, fmt.Sprintf("no columns of %v hold the values of %v", got.Fields, want.Fields)
}

// column is a column of got that holds a column of want, and how.
type column struct {
	index int
	scale scale
}

// assign tries each column of got, unused so far, for want's column i, and
// then the next ones, until the rows match.
func assign(want, got [][]cell, scales []scale, cols []column, i int) bool {
	if i == len(cols) {
		return rowsMatch(want, got, cols)
	}
	width := 0
	if len(got) > 0 {
		width = len(got[0])
	}
	for k := range width {
		used := false
		for _, c := range cols[:i] {
			used = used || c.index == k
		}
		if used {
			continue
		}
		for _, s := range scales {
			cols[i] = column{index: k, scale: s}
			if columnMatches(want, got, i, cols[i]) && assign(want, got, scales, cols, i+1) {
				return true
			}
		}
	}
	return false
}

// columnMatches reports whether want's column i and got's column c hold the
// same values, in any order: a quick test before matching whole rows.
func columnMatches(want, got [][]cell, i int, c column) bool {
	used := make([]bool, len(got))
	for _, row := range want {
		found := false
		for r, other := range got {
			if !used[r] && c.scale.equal(row[i], other[c.index]) {
				used[r], found = true, true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// rowsMatch pairs each row of want with a row of got that has its values in
// cols.
func rowsMatch(want, got [][]cell, cols []column) bool {
	used := make([]bool, len(got))
	for _, row := range want {
		found := false
		for r, other := range got {
			if used[r] {
				continue
			}
			same := true
			for i, c := range cols {
				same = same && c.scale.equal(row[i], other[c.index])
			}
			if same {
				used[r], found = true, true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func normalizeAll(records [][]any) [][]cell {
	out := make([][]cell, len(records))
	for i, r := range records {
		out[i] = make([]cell, len(r))
		for j, v := range r {
			out[i][j] = normalize(v)
		}
	}
	return out
}
