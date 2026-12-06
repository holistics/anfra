package docs

import (
	"bytes"
	"testing"
)

func TestAsset(t *testing.T) {
	text := "Intro.\n\n## Syntax\n\nrunning_total(metric)\n"
	corpus := Corpus{
		Versions: []Version{{Bundle: "amql-guides", Source: "amql", Commit: "abc"}},
		Folders:  []Folder{{ID: "amql:/aql/", Title: "AQL"}},
		Pages:    []Page{{ID: "amql:/aql/running-total", Title: "Running totals", Text: text, Chunks: Chunks(text)}},
	}
	var first, second bytes.Buffer
	if err := WriteAsset(&first, corpus); err != nil {
		t.Fatal(err)
	}
	if err := WriteAsset(&second, corpus); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Error("two writes of the same corpus gave different bytes")
	}
	got, err := ReadAsset(&first)
	if err != nil {
		t.Fatal(err)
	}
	if got.corpus.Pages[0].Text != text || got.corpus.Pages[0].Chunks[0].Anchor != "syntax" || got.corpus.Folders[0].ID != "amql:/aql/" {
		t.Errorf("ReadAsset gave %+v, want the corpus that was written", got.corpus)
	}
}
