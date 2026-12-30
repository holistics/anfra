// Package repoconfig is a repo's settings file as the CLI keeps it on disk:
// where it is in a folder, reading it there, and changing one setting in it
// (Set, Unset), which changes nothing but that setting. What the settings
// are, and how they're read and layered, is shared/repoconfig's.
package repoconfig

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/shared/repoconfig"
)

// FileName is the settings file, in the repo's config folder.
const FileName = "config.yml"

// Config is a repo's settings (shared/repoconfig.Config).
type Config = repoconfig.Config

// RelPath is the settings file's path in a repo, as messages name it.
const RelPath = repoconfig.FilePath

// UseV2Compiler is whether the invocation's AQL compiles and type-checks with
// the AQL v2 compiler: the compiler its host set (AQLCompiler), or else a local
// repo's aql.compiler.version, read on every call, so an edit needs no
// restart. A managed repo with none set uses v1.
func UseV2Compiler(cc command.CommandContext) (bool, error) {
	if cc.AQLCompiler != "" {
		return cc.AQLCompiler == "v2", nil
	}
	local, ok := cc.Repo.Local()
	if !ok {
		return false, nil
	}
	c, err := Read(local.Dir)
	if err != nil {
		return false, err
	}
	return c.UseV2Compiler(), nil
}

// Path is the settings file of the repo at dir.
func Path(dir string) string { return filepath.Join(dir, repo.ConfigDirName, FileName) }

// LocalPath is the member's own settings file in the repo at dir
// (repoconfig.LocalFilePath).
func LocalPath(dir string) string {
	return filepath.Join(dir, filepath.FromSlash(repoconfig.LocalFilePath))
}

// Read is the settings the repo at dir runs with on this machine: its settings
// file, with the member's own file laid over it, key by key. None set when it
// has neither. A key anfra doesn't know, or a value it doesn't take, in either
// file is an error rather than ignored, since an ignored setting fails without
// a sign.
func Read(dir string) (Config, error) {
	shared, local, err := ReadLayers(dir)
	if err != nil {
		return Config{}, err
	}
	c, broken := repoconfig.Layer(shared, local)
	if len(broken) > 0 { // ParseRows checked each row, so this is a bug
		return Config{}, broken[0].Err
	}
	if err := c.Check(); err != nil {
		if len(local) > 0 {
			return Config{}, fmt.Errorf("%s with %s: %w", RelPath, repoconfig.LocalFilePath, err)
		}
		return Config{}, fmt.Errorf("%s: %w", RelPath, err)
	}
	return c, nil
}

// ReadShared is the repo's settings file alone, without the member's own:
// what a publish sends, and what everyone who has the repo gets.
func ReadShared(dir string) (Config, error) {
	raw, err := os.ReadFile(Path(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	return repoconfig.Parse(RelPath, raw)
}

// LocalKeys are the settings the member's own file in the repo at dir sets,
// in the file's order: none when it has no such file.
func LocalKeys(dir string) ([]repoconfig.Key, error) {
	rows, err := readRows(LocalPath(dir), repoconfig.LocalFilePath)
	keys := make([]repoconfig.Key, len(rows))
	for i, r := range rows {
		keys[i] = r.Key
	}
	return keys, err
}

// readRows is what the settings file at path sets: none when there's no file.
// name is how messages name it.
func readRows(path, name string) ([]repoconfig.Setting, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: a settings file of the repo anfra runs in
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return repoconfig.ParseSettings(name, raw)
}

// ReadLayers is what each settings file of the repo at dir sets: its own, and
// the member's (LocalPath).
func ReadLayers(dir string) (shared, local []repoconfig.Setting, err error) {
	if shared, err = readRows(Path(dir), RelPath); err != nil {
		return nil, nil, err
	}
	if local, err = readRows(LocalPath(dir), repoconfig.LocalFilePath); err != nil {
		return nil, nil, err
	}
	return shared, local, nil
}

// Hint is how a message names a setting, for a person to find it:
// ".anfra/config.yml org.url".
func Hint(section, key string) string {
	return repo.ConfigDirName + "/" + FileName + " " + section + "." + key
}
