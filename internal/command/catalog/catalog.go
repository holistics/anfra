// Package catalog is the commands over the local search catalog: ingest builds
// it from the repo's context sources, search queries it, and lineage traces
// fields through it.
package catalog

import (
	"context"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/connector"
	"github.com/holistics/anfra/internal/connector/sqlrun"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/ingest"
	"github.com/holistics/anfra/internal/search"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// Ingest builds the local search catalog from context sources.
var Ingest = command.Define(command.Def[IngestInput, string]{
	Name:       "ingest",
	Short:      "Build the local search catalog from the repo's context sources",
	Idempotent: true, // rebuilds the same catalog
	Timeout:    30 * time.Minute,
	Needs:      func(IngestInput) command.Sidecars { return command.Sidecars{Node: true, CanalQuery: true} },
	Run: func(ctx context.Context, cc command.CommandContext, in IngestInput) (string, error) {
		if err := command.RequireSidecars(cc, command.Sidecars{Node: true, CanalQuery: true}); err != nil {
			return "", err
		}
		err := ingest.Run(ctx, cc.Clients.Node, ingest.Request{
			Context:     anfranode.CatalogContextOf(cc.Repo, cc.Clients.CanalQuery.BaseURL()),
			Source:      in.Source,
			DataSources: cc.ResolveDataSources,
			RunSQL: func(sources datasource.DataSources, dataSource string) connector.RunSQL {
				return sqlrun.Canal(cc, sources, dataSource)
			},
		})
		if err != nil {
			return "", err
		}
		return "ingest complete", nil
	},
})

// Search searches the local catalog.
var Search = command.Define(command.Def[SearchInput, anfranode.CatalogSearchResult]{
	Name:     "search",
	Short:    "Search the local catalog",
	ReadOnly: true,
	Needs:    func(SearchInput) command.Sidecars { return command.Sidecars{Node: true, CanalQuery: true} },
	Check:    SearchInput.check,
	Run: func(ctx context.Context, cc command.CommandContext, in SearchInput) (anfranode.CatalogSearchResult, error) {
		if err := command.RequireSidecars(cc, command.Sidecars{Node: true, CanalQuery: true}); err != nil {
			return nil, err
		}
		return search.Run(ctx, cc.Clients.Node, cc.Clients.CanalQuery, cc.Repo, search.Request{
			Query: strings.TrimSpace(strings.Join(in.Query, " ")), Limit: in.Limit, Offset: in.Offset,
		})
	},
})

// IngestInput is ingest's input.
type IngestInput struct {
	Source string `json:"source,omitempty" short:"s" doc:"the context source to ingest, every source by default"`
}

func (IngestInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[IngestInput](s)
}

// SearchInput is search's input: the query, and the page of what it matches.
type SearchInput struct {
	Query  []string `json:"query,omitempty" cli:"positional" doc:"search query"`
	Limit  int      `json:"limit,omitempty" minimum:"1" maximum:"100" doc:"the most entities to return, 50 by default"`
	Offset int      `json:"offset,omitempty" minimum:"0" doc:"skip this many entities first, to page with limit"`
}

// check refuses a blank query as the caller's mistake, on the arg they left
// blank, before any sidecar starts for a search that can't run.
func (in SearchInput) check() error {
	if strings.TrimSpace(strings.Join(in.Query, " ")) == "" {
		return command.InvalidArg("query", "required", "name what to search for")
	}
	return nil
}

func (SearchInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[SearchInput](s)
}
