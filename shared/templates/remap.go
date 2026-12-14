package templates

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/treemerge"
)

// Merged is a re-map merged into the repo's files.
type Merged struct {
	// Files are the content of each path after the merge, conflict markers
	// and all. A path of the install that is missing is deleted.
	Files map[string][]byte
	// Conflicts are the paths in conflict, in order of name.
	Conflicts []string
}

// Remap merges a re-map into the user's edits, three ways, as anfra pull
// does: base is the install as recorded, replayed (Apply with the recorded
// commit, parts and mapping), theirs the install with the new ones, and ours
// the repo's content of their paths, a path it lacks deleted. Mapped fields
// never show as edits, since base carries the old rewrite too.
func Remap(ctx context.Context, base, theirs Changeset, ours map[string][]byte) (Merged, error) {
	blobs := blobs{}
	res, err := treemerge.Merge(ctx, blobs.tree(base.Files), blobs.tree(ours), blobs.tree(theirs.Files), blobs,
		treemerge.Options{Labels: treemerge.Labels{Ours: "yours", Base: "installed", Theirs: "re-mapped"}})
	if err != nil {
		return Merged{}, err
	}
	maps.Copy(blobs, res.NewBlobs)
	merged := Merged{Files: map[string][]byte{}}
	for _, p := range res.Paths {
		if p.Result != "" {
			merged.Files[p.Path] = blobs[p.Result]
		}
		if p.Outcome == treemerge.Conflict {
			merged.Conflicts = append(merged.Conflicts, p.Path)
		}
	}
	slices.Sort(merged.Conflicts)
	return merged, nil
}

// blobs are file contents by blob id.
type blobs map[string][]byte

func (b blobs) tree(files map[string][]byte) treemerge.Tree {
	t := treemerge.Tree{}
	for p, content := range files {
		id := repoformat.BlobID(content)
		b[id] = content
		t[p] = id
	}
	return t
}

func (b blobs) ReadBlob(_ context.Context, id string) ([]byte, error) {
	content, ok := b[id]
	if !ok {
		return nil, fmt.Errorf("no blob %s", id)
	}
	return content, nil
}
