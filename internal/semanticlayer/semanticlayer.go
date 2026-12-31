// Package semanticlayer is the use case of generating the repo's semantic layer
// from its warehouses' tables, as ingest put them in the catalog: an AML table
// model per table, written to the repo.
//
// It reads the catalog that only the anfra-node of a running anfra serve keeps,
// in memory. So it works only against the server ingest ran on: a one-shot CLI
// ingest's catalog ends with its sidecars, and a restarted server has none
// until ingest runs again. This is intended.
//
// A table or model anfra-node refuses is a violation of the input it came in,
// named as the sl commands name their args: tables[i], data_source, models[i].
package semanticlayer

import (
	"context"

	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
)

// Model is a table model generated from its table.
type Model struct {
	// Name is its fully qualified name.
	Name string
	// Path is its AML file, relative to the repo.
	Path string
	// Changed is whether its content differs from the file at Path, so the file
	// was written. A new model's always does.
	Changed bool
	// Warnings are columns or fields that need attention.
	Warnings []string
}

// Add generates a new model for each of tables, of dataSource, and writes
// them, in the order of tables. A table that already has a model is refused.
func Add(ctx context.Context, node *anfranode.Client, r repo.Repo, dataSource string, tables []string) ([]Model, error) {
	catalogContext, err := anfranode.CatalogContextOf(r, "")
	if err != nil {
		return nil, err
	}
	req := anfranode.SLGenerateRequest{Context: catalogContext, DataSource: dataSource, Tables: tables}
	return generate(ctx, node, r, req, anfranode.ArgMap{"dataSource": "data_source", "tables": "tables"})
}

// Update generates each of models again from its table, keeping its custom
// fields, comments and user properties, and writes those that changed, in the
// order of models.
func Update(ctx context.Context, node *anfranode.Client, r repo.Repo, models []string) ([]Model, error) {
	catalogContext, err := anfranode.CatalogContextOf(r, "")
	if err != nil {
		return nil, err
	}
	req := anfranode.SLGenerateRequest{Context: catalogContext, Models: models}
	return generate(ctx, node, r, req, anfranode.ArgMap{"models": "models"})
}

// generate asks anfra-node for the models req selects, and writes those that
// changed. A refused param in args is a violation of its arg.
func generate(ctx context.Context, node *anfranode.Client, r repo.Repo, req anfranode.SLGenerateRequest, args anfranode.ArgMap) ([]Model, error) {
	result, err := node.SLGenerate(ctx, req)
	if v, ok := anfranode.Violation(err, args); ok {
		return nil, apperr.EncapsulateWith(err, apperr.ValidationFailed, v.Message, apperr.Violate(v))
	}
	if err != nil {
		return nil, err
	}

	var files []repo.File
	models := make([]Model, len(result.Models))
	for i, generated := range result.Models {
		if generated.Changed {
			files = append(files, repo.File{Path: generated.Path, Content: generated.Content})
		}
		models[i] = Model{Name: generated.ModelName, Path: generated.Path, Changed: generated.Changed, Warnings: generated.Warnings}
	}
	for _, write := range r.WriteFiles(files) {
		if write.Err != nil {
			return nil, write.Err
		}
	}
	return models, nil
}
