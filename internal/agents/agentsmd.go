package agents

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/holistics/anfra/internal/clierr"
)

// The anfra block of a repo's AGENTS.md, between its markers. anfra replaces
// only this block, so the rest of the file stays the repo's own.
const (
	blockBegin = "<!-- anfra:begin -->"
	blockEnd   = "<!-- anfra:end -->"

	block = blockBegin + `
## anfra

This is an anfra repo.

- Use the anfra skills for work in this repo. They know anfra's languages and commands, so you'll work more
  accurately and efficiently with them than from memory.
- Answer a question about this repo's data in chat, or, when it needs a page (a dashboard, a report, a chart),
  build an anfra Data App with the ` + "`anfra-build-data-app`" + ` skill. Don't build that page as one of the agent's default artifacts,
  such as a Claude artifact, a ChatGPT or Gemini canvas, or a standalone HTML file, because a Data App is the best practice here.
  It gives live data, governed queries, traceability, built-in interactions, and analytics functions.
- Check a command with ` + "`anfra <command> --help`" + ` rather than guessing; ` + "`anfra --help`" + ` lists the commands.
  Before scripting a call or reading its result, ` + "`--schema`" + ` gives its exact input and output
  (` + "`--schema --jq '.output | del(.. | .description?)'`" + `: the output alone, without descriptions).
- anfra commands write their answer to stdout: most as a YAML document, a few for a person. To get it structured,
  pass ` + "`--yaml`" + ` (or ` + "`--json`" + `). To avoid any question or interaction, pass ` + "`--non-interactive`" + `: a command that
  would ask fails instead. Warnings and errors go to stderr as YAML documents (JSONL with ` + "`--json`" + `), each with a
  ` + "`code`" + ` to act on, and a failed command exits non-zero.
- ` + "`anfra status`" + ` gives the logs' location (` + "`repo.logs`" + `). There you find the server's and the apps' logs,
  errors included, which help when building and debugging.
- Docs: ` + "`anfra docs search`" + ` finds the anfra, AML and AQL docs for this anfra's version, and
  ` + "`anfra docs read <id>`" + ` reads them. Pass several queries to one search, each in quotes: the name you expect,
  a paraphrase and a related term, such as ` + "`anfra docs search \"running total\" \"cumulative sum\"`" + `.
  ` + "`read`" + ` also takes the name of a function, an error code or an AML type, such as ` + "`running_total`" + `,
  ` + "`ERR-104`" + ` or ` + "`Dataset.models`" + `. Prefer them to the websites, which describe the latest version.

Keeping the skills working:

- Once per session, before your first anfra command, run ` + "`anfra version --skills <version>`" + `, with the version
  from the ` + "`anfra skills`" + ` line at the end of an anfra skill you've loaded, or ` + "`--skills unknown`" + ` if it has no such
  line. Follow the hints it prints. If anfra doesn't know ` + "`--skills`" + `, it's out of date: ask the user to run
  ` + "`anfra update`" + `.
- If the anfra skills aren't available to you, run ` + "`anfra agent setup --agent <your id>`" + ` and follow what it says,
  then ask the user to restart you. If that fails, install them as ` + readmeURL + ` says
  for the agent you are.
` + blockEnd + "\n"

	// claudeImport makes Claude Code read AGENTS.md, which it does on its own
	// only when no CLAUDE.md exists.
	claudeImport = "@AGENTS.md"
)

// Block is the state of a repo's anfra block in AGENTS.md, and of the import
// in its CLAUDE.md.
type Block struct {
	State BlockState
	// HasClaudeMD: the repo has a CLAUDE.md.
	HasClaudeMD bool
	// NoImport: the repo has a CLAUDE.md, which doesn't import AGENTS.md.
	NoImport bool
}

// BlockState is the state of the anfra block itself.
type BlockState string

const (
	BlockMissing  BlockState = "missing"
	BlockOutdated BlockState = "outdated" // other than what this anfra writes
	BlockUpToDate BlockState = "up-to-date"
)

// CheckBlock reports the anfra block in repoDir's AGENTS.md, and the import in
// its CLAUDE.md, when it has one.
func CheckBlock(repoDir string) (Block, error) {
	md, err := readRegular(filepath.Join(repoDir, "AGENTS.md"))
	if err != nil {
		return Block{}, err
	}
	var b Block
	current, found := currentBlock(md)
	if keepsCRLF { // a CRLF file's block reads as LF
		current = strings.ReplaceAll(current, "\r\n", "\n")
	}
	switch {
	case !found:
		b.State = BlockMissing
	case current != block:
		b.State = BlockOutdated
	default:
		b.State = BlockUpToDate
	}
	if linksToAgentsMD(repoDir) {
		b.HasClaudeMD = true
		return b, nil
	}
	claude, err := readRegular(filepath.Join(repoDir, "CLAUDE.md"))
	if err != nil {
		return Block{}, err
	}
	b.HasClaudeMD = claude != nil
	b.NoImport = claude != nil && !hasLine(claude, claudeImport)
	return b, nil
}

// WriteBlock writes the anfra block into repoDir's AGENTS.md: it adds it to the
// file, creating it, or replaces the block that is there. It adds the import
// to the repo's CLAUDE.md, when it has one. It refuses a symlink, which would
// write outside the repo. It says whether it wrote the block, and the import.
// A failure to add the import is an *ImportError, so that a caller can tell it
// from a failure to write the block.
func WriteBlock(repoDir string) (wroteBlock, wroteImport bool, err error) {
	path := filepath.Join(repoDir, "AGENTS.md")
	md, err := readRegular(path)
	if err != nil {
		return false, false, err
	}
	if next := withBlock(md); !bytes.Equal(next, md) {
		if err := os.WriteFile(path, next, 0o644); err != nil { //nolint:gosec // G306: a committed doc
			return false, false, err
		}
		wroteBlock = true
	}

	if linksToAgentsMD(repoDir) {
		return wroteBlock, false, nil
	}
	claudePath := filepath.Join(repoDir, "CLAUDE.md")
	claude, err := readRegular(claudePath)
	if err != nil {
		return wroteBlock, false, &ImportError{err}
	}
	if claude == nil || hasLine(claude, claudeImport) {
		return wroteBlock, false, nil
	}
	sep := "\n"
	if len(claude) > 0 && !bytes.HasSuffix(claude, []byte("\n")) {
		sep = "\n\n"
	}
	if err := os.WriteFile(claudePath, append(claude, []byte(sep+claudeImport+"\n")...), 0o644); err != nil { //nolint:gosec // G306: as above
		return wroteBlock, false, &ImportError{err}
	}
	return wroteBlock, true, nil
}

// ImportError is WriteBlock failing on CLAUDE.md, after AGENTS.md is done, so
// that setup doesn't report the block as unwritten. Its text is its cause's.
type ImportError struct{ Err error }

func (e *ImportError) Error() string { return e.Err.Error() }
func (e *ImportError) Unwrap() error { return e.Err }

// linksToAgentsMD reports whether repoDir's CLAUDE.md is a symlink to its
// AGENTS.md, a common setup: Claude Code then reads AGENTS.md through it, so
// it needs no import, and anfra has nothing to read or write in it.
func linksToAgentsMD(repoDir string) bool {
	claude := filepath.Join(repoDir, "CLAUDE.md")
	if fi, err := os.Lstat(claude); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		return false
	}
	target, err := filepath.EvalSymlinks(claude)
	if err != nil {
		return false
	}
	agentsMD, err := filepath.EvalSymlinks(filepath.Join(repoDir, "AGENTS.md"))
	return err == nil && target == agentsMD
}

// readRegular reads a file of the repo: nil when it doesn't exist, an error
// when it is a symlink or not a regular file.
func readRegular(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch name := filepath.Base(path); {
	case fi.Mode()&fs.ModeSymlink != 0:
		return nil, clierr.Precondition("%s is a symlink, which anfra doesn't follow, so that it never changes a file outside the repo. "+
			"Replace it with a regular file (such as a copy of the file it points to), and run `anfra agent setup` again.", name)
	case !fi.Mode().IsRegular():
		return nil, clierr.Precondition("%s isn't a regular file. Replace it with one, and run `anfra agent setup` again.", name)
	}
	return os.ReadFile(path) //nolint:gosec // G304: a file of the repo being set up
}

// currentBlock is the anfra block in md, markers and the line end after them
// included; false when it has none.
func currentBlock(md []byte) (string, bool) {
	s := string(md)
	begin := strings.Index(s, blockBegin)
	if begin < 0 {
		return "", false
	}
	end := strings.Index(s[begin:], blockEnd)
	if end < 0 {
		return "", false
	}
	end += begin + len(blockEnd)
	switch {
	case strings.HasPrefix(s[end:], "\n"):
		end++
	case keepsCRLF && strings.HasPrefix(s[end:], "\r\n"):
		end += 2
	}
	return s[begin:end], true
}

// keepsCRLF reports whether a file saved with CRLF line breaks keeps them when
// anfra adds its block, and reads its block as LF: on Windows, where editors
// save CRLF. Linux and macOS take the file's bytes as they are.
const keepsCRLF = runtime.GOOS == "windows"

// withBlock is md with this anfra's block: in place of the block it has, else
// appended after a blank line.
func withBlock(md []byte) []byte {
	s := string(md)
	nl, b := "\n", block
	if n := strings.Count(s, "\n"); keepsCRLF && n > 0 && strings.Count(s, "\r\n") == n {
		nl, b = "\r\n", strings.ReplaceAll(block, "\n", "\r\n")
	}
	if current, ok := currentBlock(md); ok {
		return []byte(strings.Replace(s, current, b, 1))
	}
	switch {
	case s == "", strings.HasSuffix(s, nl+nl):
	case strings.HasSuffix(s, nl):
		s += nl
	default:
		s += nl + nl
	}
	return []byte(s + b)
}

func hasLine(md []byte, line string) bool {
	for l := range strings.SplitSeq(string(md), "\n") {
		if strings.TrimSpace(l) == line {
			return true
		}
	}
	return false
}
