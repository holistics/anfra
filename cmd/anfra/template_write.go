package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/shared/templates"
)

// dataSourceFiles are the repo's data source files: data_sources.yml, which
// holds credentials, then its committed example.
var dataSourceFiles = []struct {
	path string
	mode os.FileMode
}{
	{repo.ConfigDirName + "/" + datasource.FileName, 0o600},
	{repo.ConfigDirName + "/" + datasource.FileName + ".example", 0o644},
}

// installWrite is what add writes into a repo: files to create, files the repo
// must still hold as they are, and data sources to add.
type installWrite struct {
	created     map[string][]byte
	reused      map[string][]byte
	dataSources []templates.DataSource
}

// write writes w into the repo at dir, all of it or nothing. Every path goes
// through the repo's folder, so none reaches outside it, a link's target
// included. A file to create must not exist, and a file reused must still
// hold its bytes: either may have changed since the install was planned.
func (w installWrite) write(dir string) (err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, p := range sortedKeys(w.reused) {
		got, err := root.ReadFile(p)
		if err != nil || !bytes.Equal(got, w.reused[p]) {
			return clierr.Precondition("Your repo's %s changed since the install was planned, so nothing was written. Run anfra template add again.", p)
		}
	}
	var undo []func()
	defer func() {
		if err != nil {
			for _, u := range slices.Backward(undo) {
				u()
			}
		}
	}()
	for _, p := range sortedKeys(w.created) {
		made, err := mkdirs(root, path.Dir(p))
		undo = append(undo, func() {
			for _, d := range slices.Backward(made) {
				_ = root.Remove(d)
			}
		})
		if err != nil {
			return unwritten(p, err)
		}
		f, err := root.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // G302: repo files, committed and published
		if errors.Is(err, fs.ErrExist) {
			return clierr.Precondition("Your repo has %s now, which the install was planned to create, so nothing was written. Run anfra template add again.", p)
		}
		if err != nil {
			return unwritten(p, err)
		}
		undo = append(undo, func() { _ = root.Remove(p) })
		_, err = f.Write(w.created[p])
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return unwritten(p, err)
		}
	}
	if len(w.dataSources) == 0 {
		return nil
	}
	return editDataSources(root, &undo, func(content []byte) ([]byte, error) {
		have, err := templates.ParseDataSources(content)
		if err != nil {
			return nil, err
		}
		var lacking []templates.DataSource
		for _, ds := range w.dataSources {
			if !slices.ContainsFunc(have, func(h templates.DataSource) bool { return h.Name == ds.Name }) {
				lacking = append(lacking, ds)
			}
		}
		return templates.AddDataSources(content, lacking)
	})
}

// unwritten is the failure to write p, after which nothing is left written.
func unwritten(p string, err error) error {
	return fmt.Errorf("write %s, so nothing was written: %w", p, err)
}

// mkdirs makes folder and the folders above it that root lacks, and is those
// it made, from the top.
func mkdirs(root *os.Root, folder string) ([]string, error) {
	var missing []string
	for d := folder; d != "."; d = path.Dir(d) {
		if _, err := root.Lstat(d); err == nil {
			break
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		missing = append(missing, d)
	}
	slices.Reverse(missing)
	for i, d := range missing {
		if err := root.Mkdir(d, 0o750); err != nil {
			return missing[:i], err
		}
	}
	return missing, nil
}

// editDataSources rewrites each data source file in root with edit, one
// missing taken as empty, adding to undo what puts each back.
func editDataSources(root *os.Root, undo *[]func(), edit func([]byte) ([]byte, error)) error {
	for _, f := range dataSourceFiles {
		content, err := root.ReadFile(f.path)
		existed := err == nil
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		out, err := edit(content)
		if err != nil {
			return clierr.Precondition("Can't change %s, so nothing was changed: %v.", f.path, err)
		}
		if bytes.Equal(out, content) {
			continue
		}
		made, err := mkdirs(root, path.Dir(f.path))
		if err != nil {
			return err
		}
		*undo = append(*undo, func() {
			if existed {
				_ = root.WriteFile(f.path, content, f.mode)
			} else {
				_ = root.Remove(f.path)
			}
			for _, d := range slices.Backward(made) {
				_ = root.Remove(d)
			}
		})
		if err := root.WriteFile(f.path, out, f.mode); err != nil {
			return err
		}
	}
	return nil
}
