// Command docs-corpus builds the docs that `anfra docs` serves, from the docs
// bundles that the docs repos export with `pnpm export-docs`:
//
//	ANFRA_DOCS_AMQL_GUIDES_DIR=<folder> ANFRA_DOCS_ANFRA_DOCS_DIR=<folder> \
//	  go run ./scripts/docs-corpus [-out .docs]
//
// It checks the bundles, cuts each page into chunks, and writes three files
// into the -out folder, which git ignores:
//
//	docs.gob.gz       the asset that anfra reads: the pages, their chunks and the search index
//	corpus.json       the same pages and chunks, for a person to read
//	docs-report.json  every page, whether it's included and, if not, why, and the warnings
//
// It fails, and writes nothing, when a bundle has a problem, such as a format
// it doesn't read, two pages with one id, or a link to a page that doesn't
// exist. A link to a heading that doesn't exist is a warning, as it is in the
// docs repos' exports.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/holistics/anfra/internal/docs"
	"github.com/holistics/anfra/shared/jsonkit"
)

// knownBundles are the bundles the corpus is built from, and the source that
// each one's pages belong to.
var knownBundles = []struct{ name, source string }{
	{"amql-guides", "amql"},
	{"anfra-docs", "anfra"},
}

// bundleDirEnv is the environment variable that names the folder holding a
// bundle, such as ANFRA_DOCS_AMQL_GUIDES_DIR.
func bundleDirEnv(bundle string) string {
	return "ANFRA_DOCS_" + strings.ToUpper(strings.ReplaceAll(bundle, "-", "_")) + "_DIR"
}

func main() {
	out := flag.String("out", ".docs", "the folder to write the asset, corpus.json and docs-report.json into")
	flag.Parse()

	var dirs []bundleDir
	var unset []string
	for _, b := range knownBundles {
		dir := os.Getenv(bundleDirEnv(b.name))
		if dir == "" {
			unset = append(unset, bundleDirEnv(b.name))
			continue
		}
		dirs = append(dirs, bundleDir{name: b.name, source: b.source, dir: dir})
	}
	if len(unset) > 0 {
		fmt.Fprintf(os.Stderr, "docs-corpus: set %s to the folder that `pnpm export-docs --out <folder>` wrote each bundle into.\n", strings.Join(unset, " and "))
		os.Exit(2)
	}

	corpus, report, err := build(dirs)
	var problems problemList
	if errors.As(err, &problems) {
		fmt.Fprintf(os.Stderr, "docs-corpus: %d problem(s) in the bundles. Nothing was written.\n\n%s\n", len(problems), problems)
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "docs-corpus: %v\n", err)
		os.Exit(1)
	}
	if err := write(*out, corpus, report); err != nil {
		fmt.Fprintf(os.Stderr, "docs-corpus: %v\n", err)
		os.Exit(1)
	}

	chunks := 0
	for _, p := range corpus.Pages {
		chunks += len(p.Chunks)
	}
	fmt.Printf("docs-corpus: wrote %d pages in %d chunks to %s.\n", len(corpus.Pages), chunks, filepath.Join(*out, "docs.gob.gz"))
	if n := len(report.Warnings); n > 0 {
		fmt.Printf("docs-corpus: %d warning(s), listed in %s.\n", n, filepath.Join(*out, "docs-report.json"))
	}
}

func write(out string, corpus docs.Corpus, report report) error {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	var asset bytes.Buffer
	if err := docs.WriteAsset(&asset, corpus); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "docs.gob.gz"), asset.Bytes(), 0o600); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(out, "corpus.json"), corpus); err != nil {
		return err
	}
	return writeJSON(filepath.Join(out, "docs-report.json"), report)
}

func writeJSON(file string, v any) error {
	data, err := jsonkit.MarshalIndent(v)
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(data, '\n'), 0o600)
}
