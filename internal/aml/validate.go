// Package aml is the engine's work on the repo's AML as a whole: validating it,
// and showing its objects. (A single query is the query package's.)
package aml

import (
	"context"
	"fmt"

	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
)

// RepoValidation is the outcome of validating the repo: its verdict, what in it
// failed to compile, and the validator suite's findings.
type RepoValidation struct {
	// Valid: no file failed to compile, and no validator reported an
	// "error"-severity finding.
	Valid bool `json:"valid"`
	// Diagnostics are what could not be read, and why: today, the files that
	// failed to compile. The key core.show uses for the same items.
	Diagnostics []anfranode.CompileError     `json:"diagnostics"`
	Reports     []anfranode.ValidationReport `json:"reports"`
	// Unmatched are the paths that selected no AML file. Not part of the
	// answer: the validate command decides what they mean, as it also selects
	// the repo's Data Apps by them.
	Unmatched []string `json:"-"`
}

func repoValid(diagnostics []anfranode.CompileError, reports []anfranode.ValidationReport) bool {
	if len(diagnostics) > 0 {
		return false
	}
	for _, rep := range reports {
		if rep.Severity == "error" {
			return false
		}
	}
	return true
}

// Validate validates the AML repo via the node sidecar. paths (optional) are the
// file/dir/glob selectors — expanded in the node; empty validates the whole repo.
// useV2Compiler type-checks the repo's AQL with the AQL v2 compiler.
func Validate(ctx context.Context, node *anfranode.Client, r repo.Repo, paths []string, useV2Compiler bool) (RepoValidation, error) {
	ref, err := anfranode.RefTo(r)
	if err != nil {
		return RepoValidation{}, err
	}
	res, err := node.ValidateAML(ctx, anfranode.ValidateAMLRequest{
		RepoRef: ref,
		Paths:   paths,
		Options: &anfranode.ValidateAMLOptions{UseV2Compiler: useV2Compiler},
	})
	if _, formal := err.(*apperr.Error); formal {
		return RepoValidation{}, err // such as sidecar_exited: wrapping it would hide its code
	}
	if err != nil {
		return RepoValidation{}, fmt.Errorf("validate AML for repo %s: %w", r, err)
	}
	return RepoValidation{
		Valid:       repoValid(res.CompileErrors, res.Reports),
		Diagnostics: res.CompileErrors,
		Reports:     res.Reports,
		Unmatched:   res.UnmatchedPaths,
	}, nil
}
