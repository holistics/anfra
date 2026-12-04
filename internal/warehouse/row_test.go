package warehouse

import "testing"

func TestRowPosition(t *testing.T) {
	for _, tc := range []struct {
		value any
		want  int
		ok    bool
	}{
		{"2", 2, true},
		{float64(3), 3, true},
		{"0", 0, false},
		{float64(0), 0, false},
		{float64(1.5), 0, false},
		{"x", 0, false},
		{nil, 0, false},
	} {
		got, ok := Row{"n": tc.value}.Position("n")
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("Position(%v) = %d, %v", tc.value, got, ok)
		}
	}
}
