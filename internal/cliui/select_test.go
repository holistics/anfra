package cliui

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	up, down  = "\x1b[A", "\x1b[B"
	enter     = "\r"
	space     = " "
	escape    = "\x1b"
	ctrlC     = "\x03"
	clearLine = "\x15" // Ctrl-U: deletes what is before the cursor in the entry
)

// typing gives each chunk of keys to its own read, a pause apart, so that a
// lone Esc isn't read as the start of the next key's sequence.
type typing struct {
	chunks []string
	begun  bool
}

func (k *typing) Read(p []byte) (int, error) {
	if len(k.chunks) == 0 {
		return 0, io.EOF
	}
	if k.begun {
		time.Sleep(200 * time.Millisecond)
	}
	k.begun = true
	n := copy(p, k.chunks[0])
	k.chunks = k.chunks[1:]
	return n, nil
}

func TestSelect(t *testing.T) {
	choices := []Choice{{Label: "Three", Value: "3"}, {Label: "One", Value: "1"}}
	asked := SelectOptions{Title: "Your value", Choices: choices, Other: "Type a value…", Skip: "Leave it unmapped"}
	onSecond := asked
	onSecond.Selected = 1
	checked := asked
	checked.Check = func(s string) string {
		if strings.Contains(s, " ") {
			return "No spaces."
		}
		return ""
	}
	entryOnly := SelectOptions{Title: "Your model", Other: "Type a model…", OtherText: "orders_fact", Skip: "Leave it unmapped"}
	onSkip := entryOnly
	onSkip.Selected = 1
	for _, tc := range []struct {
		name    string
		opts    SelectOptions
		keys    []string
		value   string
		skipped bool
		err     error
	}{
		{name: "Enter takes the row the cursor starts on", opts: onSecond, keys: []string{enter}, value: "1"},
		{name: "Down moves", opts: asked, keys: []string{down + enter}, value: "1"},
		{name: "Up moves", opts: onSecond, keys: []string{up + enter}, value: "3"},
		{name: "a typed answer, trimmed", opts: asked, keys: []string{down + down + enter + " 7 " + enter}, value: "7"},
		{name: "an empty entry is not an answer", opts: asked, keys: []string{down + down + enter + enter + "7" + enter}, value: "7"},
		{name: "Check refuses, then accepts", opts: checked, keys: []string{down + down + enter + "a b" + enter + clearLine + "ab" + enter}, value: "ab"},
		{name: "the Skip row", opts: asked, keys: []string{down + down + down + enter}, skipped: true},
		{name: "Esc on the entry goes back to the rows", opts: asked, keys: []string{down + down + enter + "7", escape, up + enter}, value: "1"},
		{name: "Esc on the rows cancels", opts: asked, keys: []string{escape}, err: context.Canceled},
		{name: "Ctrl-C on the entry cancels", opts: asked, keys: []string{down + down + enter + ctrlC}, err: context.Canceled},
		{name: "no choices opens on the entry", opts: entryOnly, keys: []string{enter}, value: "orders_fact"},
		{name: "no choices, Esc reaches the Skip row", opts: entryOnly, keys: []string{escape, down + enter}, skipped: true},
		{name: "no choices, cursor on Skip", opts: onSkip, keys: []string{enter}, skipped: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			value, skipped, err := Select(ctx, &typing{chunks: tc.keys}, io.Discard, tc.opts)
			if !errors.Is(err, tc.err) {
				t.Fatalf("error %v, want %v", err, tc.err)
			}
			if value != tc.value || skipped != tc.skipped {
				t.Errorf("answered (%q, skipped %v), want (%q, skipped %v)", value, skipped, tc.value, tc.skipped)
			}
		})
	}
}

func TestChecklist(t *testing.T) {
	rows := []ChecklistRow{{Label: "sales", Ticked: true}, {Label: "finance"}}
	needOne := func(ticked []bool) string {
		if slices.Contains(ticked, true) {
			return ""
		}
		return "Tick one."
	}
	for _, tc := range []struct {
		name string
		keys string
		want []bool
		err  error
	}{
		{name: "Enter keeps the rows as they are", keys: enter, want: []bool{true, false}},
		{name: "Space ticks and unticks", keys: space + down + space + enter, want: []bool{false, true}},
		{name: "a ticks all", keys: "a" + enter, want: []bool{true, true}},
		{name: "a unticks all when all are ticked", keys: "aa" + space + enter, want: []bool{true, false}},
		{name: "check blocks Enter", keys: space + enter + down + space + enter, want: []bool{false, true}},
		{name: "Esc cancels", keys: escape, err: context.Canceled},
		{name: "Ctrl-C cancels", keys: ctrlC, err: context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			got, err := Checklist(ctx, strings.NewReader(tc.keys), io.Discard, "Datasets", rows, needOne)
			if !errors.Is(err, tc.err) {
				t.Fatalf("error %v, want %v", err, tc.err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("ticked %v, want %v", got, tc.want)
			}
		})
	}
}
