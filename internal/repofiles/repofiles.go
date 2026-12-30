// Package repofiles is which files in a folder make up the repo there: the rule
// (shared/repoformat) with the repo's own ignore setting, and the walk that
// lists them. Local commands, publish and anfra serve all take a repo's files
// from here, so what works on this machine is what gets published
// (docs/designs/project-files.md).
package repofiles

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/repoformat"
)

// ReadIgnore is the ignore setting of the repo at dir, as its settings file
// says now: none without a file. It reads that setting alone, so a mistake in
// another one, which the commands that use it report, stops nothing here. A
// list it can't read fails with repo_settings_invalid, never as no list, which
// would let in files the repo leaves out.
func ReadIgnore(dir string) (repoformat.Ignore, error) {
	raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(repoformat.ConfigFile)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ParseIgnore(raw)
}

// ParseIgnore is ReadIgnore of a settings file's content.
func ParseIgnore(raw []byte) (repoformat.Ignore, error) {
	var settings struct {
		Ignore repoformat.Ignore `yaml:"ignore"`
	}
	if err := yaml.Unmarshal(raw, &settings); err != nil {
		return nil, invalidSettings(fmt.Errorf("anfra can't read which files %s ignores: %w", repoformat.ConfigFile, err))
	}
	if err := settings.Ignore.Check(); err != nil {
		return nil, invalidSettings(fmt.Errorf("%s: %w", repoformat.ConfigFile, err))
	}
	return settings.Ignore, nil
}

// invalidSettings is err, a sentence for the user, as repo_settings_invalid.
func invalidSettings(err error) error {
	return apperr.Encapsulate(err, errcode.RepoSettingsInvalid, strings.TrimSuffix(err.Error(), ".")+".")
}

// Walk calls fn with each file of the repo at dir that a publish would carry,
// by its slash-separated path in the repo. It doesn't enter a folder that can
// hold none, so a large node_modules costs nothing, nor follow a symlink to a
// folder. d may be a symlink, or another file that isn't regular: what that
// means is fn's to say.
func Walk(dir string, ignore repoformat.Ignore, fn func(rel string, d fs.DirEntry) error) error {
	// WalkDir doesn't enter a root that is itself a symlink.
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case rel == ".":
			return nil
		case d.IsDir() && rel == path.Dir(repoformat.ConfigFile):
			return nil // for the settings file. Publishable leaves out the rest
		case d.IsDir() && !ignore.Folder(rel):
			return filepath.SkipDir
		case d.IsDir() || !ignore.Publishable(rel):
			return nil
		}
		return fn(rel, d)
	})
}

// AML is the paths of the AML files of the repo at dir, sorted: what a local
// command compiles. Never nil, so that a repo without any reads as that, and
// not as files left unsaid.
func AML(dir string) ([]string, error) {
	ignore, err := ReadIgnore(dir)
	if err != nil {
		return nil, err
	}
	files := []string{}
	err = Walk(dir, ignore, func(rel string, d fs.DirEntry) error {
		if !strings.HasSuffix(rel, ".aml") {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			// A symlink to a file is read as that file; one to a folder isn't followed.
			if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil && info.IsDir() {
				return nil
			}
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list the repo's AML files: %w", err)
	}
	slices.Sort(files)
	return files, nil
}
