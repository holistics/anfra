package publish

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/holistics/anfra/internal/cliui"
	"github.com/holistics/anfra/internal/cloudapi"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/repo"
)

// offerDataSourcesToOrg adds to the org the data sources this repo uses here
// (.anfra/data_sources.yml) and the org lacks, one at a time, each once the
// person agrees: asked at a terminal, or --create-data-sources without one. A
// connection, credentials included, is never sent unasked, not even to check it.
// Each is checked before it is created; one the server cannot reach is created
// only when the person chooses to. Nothing here stops the publish: a data source
// the org lacks fails only the queries on the models that use it.
//
// Never changed: a data source the org has, though it differs from this one;
// separate connections per environment are the point of keeping them out of the
// repo. A type that differs is said, since the two compile to different SQL.
//
// Never offered: a DuckDB one (localOnly), whose database is a file on this
// machine. At a terminal, copying the file to the person's MotherDuck account is
// offered instead, and the org given a data source on the copy (mdCopy); else
// what to do is said.
//
// m is the org, its client and the terminal, as copying needs them too.
func offerDataSourcesToOrg(ctx context.Context, m *mdCopy, dir string, create bool) error {
	c, p, t := m.c, m.p, m.t
	p.Section("Data sources")
	defer p.Section("")
	m.ask = asking(p, m.ask)
	if m.input != nil {
		m.input = inputting(p, m.input)
	}
	ask := m.ask
	local, err := localDataSources(dir)
	if err != nil {
		t.Warn("data_sources_not_checked", "Not checking the org's data sources: %v", errMessage(err))
		return nil
	}
	if local == nil {
		return nil
	}
	dialects, err := local.Dialects(ctx)
	if err != nil {
		t.Warn("data_sources_not_checked", "Not checking the org's data sources: %v", errMessage(err))
		return nil
	}
	have, err := c.ListDataSources(ctx)
	if cloudapi.IsForbidden(err) {
		names := strings.Join(local.Names(), ", ")
		t.Warn("data_sources_not_checked", "Not checking the org's data sources: listing them needs permission to query data sources.")
		t.Hint("Ask an org admin to check the org has %s.", names)
		return nil
	}
	if err != nil {
		return err
	}
	byName := make(map[string]cloudapi.DataSource, len(have))
	for _, d := range have {
		byName[d.Name] = d
	}

	var missing, files []datasource.DataSource
	var skipped []string
	for _, d := range dialects {
		name := d.Name
		if r, ok := byName[name]; ok {
			if r.Type != d.DBType && !sameSQL[[2]string{d.DBType, r.Type}] {
				t.Warn("data_source_type_differs", "Data source %s is %s here and %s on the org: the org's models compile to %s's SQL.", name, d.DBType, r.Type, r.Type)
			}
			continue
		}
		// Only a data source the org lacks is resolved: one whose variables
		// aren't set here can't be offered, but doesn't stop the others.
		l, err := local.DataSource(name)
		if err != nil {
			t.Warn("data_source_not_offered", "Data source %s can't be offered to the org: %v", name, errMessage(err))
			skipped = append(skipped, name)
			continue
		}
		if localOnly[l.DBType] {
			files = append(files, l)
			continue
		}
		missing = append(missing, l)
	}

	if len(files) > 0 {
		m.lookAhead(ctx) // done by when the DuckDB ones are asked about
	}
	for i, d := range missing {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !create {
			yes, asked := Confirm(ask, fmt.Sprintf("Data source %s (%s) is not on the org yet. Create it? "+
				"Its connection, credentials included, is sent to the server.", d.Name, d.DBType))
			if !asked {
				for _, rest := range missing[i:] {
					skipped = append(skipped, rest.Name)
				}
				t.Hint("Pass --create-data-sources to add the data sources the org lacks without a terminal to ask; their connections are sent to the server.")
				break
			}
			if !yes {
				skipped = append(skipped, d.Name)
				continue
			}
		}
		created, err := createDataSource(ctx, c, d, p, t, ask)
		if cloudapi.IsForbidden(err) {
			names := make([]string, 0, len(missing)-i)
			for _, rest := range missing[i:] {
				names = append(names, rest.Name)
			}
			t.Warn("data_sources_missing", "Only an org admin can add data sources, so %s weren't added: queries on the models using them fail until the org has them.", strings.Join(names, ", "))
			t.Hint("Ask an org admin to add %s.", strings.Join(names, ", "))
			return nil
		}
		if err != nil {
			return err
		}
		if !created {
			skipped = append(skipped, d.Name)
		}
	}
	copied, err := offerCopies(ctx, m, dir, files)
	if err != nil {
		return err
	}
	for _, d := range files {
		if !slices.Contains(copied, d.Name) {
			skipped = append(skipped, d.Name)
		}
	}
	if len(skipped) > 0 {
		t.Warn("data_sources_missing", "Queries on the models using %s fail until the org has them.", strings.Join(skipped, ", "))
	}
	return nil
}

// offerCopies offers to copy each DuckDB file of sources to MotherDuck, once per
// file, and answers the data sources then created on the org. One whose file is
// not here is said, with what to do.
func offerCopies(ctx context.Context, m *mdCopy, dir string, sources []datasource.DataSource) (copied []string, err error) {
	files, rest := duckdbFiles(dir, sources)
	for _, d := range rest {
		m.t.Warn("data_source_local_file", "Data source %s (%s) uses a local file that the org's server can't read, so it won't be created on the org.", d.Name, d.DBType)
		m.t.Hint("To use %s on the org, load its data into a warehouse the server can reach, and add that to the org as %s.", d.Name, d.Name)
	}
	defer m.finish(ctx)
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return copied, err
		}
		created, err := m.offer(ctx, f, len(files)-i-1)
		copied = append(copied, created...)
		if cloudapi.IsForbidden(err) {
			m.p.Warn("Only an org admin can add data sources. The uploaded database is in your MotherDuck account for an admin to add.")
			return copied, nil
		}
		if err != nil {
			return copied, err
		}
	}
	return copied, nil
}

// localOnly is the types whose database is on this machine, which an org's
// server never reads: anfra-cloud refuses them, as reading files on its own disk.
var localOnly = map[string]bool{"duckdb": true}

// sameSQL is the pairs of types, here and on the org, that compile to the same
// SQL: a DuckDB file here, copied to MotherDuck there.
var sameSQL = map[[2]string]bool{{"duckdb", "motherduck"}: true}

// createDataSource checks the server can reach d, then creates it, or, when it
// cannot, asks whether to create it anyway; created is false for one skipped. An
// error is the server's (forbidden, for one who may not add data sources).
func createDataSource(ctx context.Context, c *cloudapi.Client, d datasource.DataSource, p *cliui.Printer, t *told, ask Prompt) (created bool, err error) {
	check, err := c.TestDataSource(ctx, cloudapi.TestDataSourceIn{Name: d.Name, Type: d.DBType, Connection: d.Connection, Settings: d.Settings})
	if err != nil {
		return false, err
	}
	if !check.OK {
		p.Fail("Data source %s (%s) is not reachable from the org's server:", d.Name, d.DBType)
		p.Detail(check.Message)
		choice, asked := ask(fmt.Sprintf("Create %s anyway?", d.Name), "create it anyway", "skip creating this data source")
		if !asked {
			t.Warn("data_source_unreachable", "Data source %s (%s) is not reachable from the org's server, so it wasn't created: %s", d.Name, d.DBType, check.Message)
			return false, nil
		}
		if choice != 0 {
			return false, nil
		}
	}
	if _, err := c.CreateDataSource(ctx, cloudapi.CreateDataSourceIn{Name: d.Name, Type: d.DBType, Connection: d.Connection, Settings: d.Settings}); err != nil {
		if cloudapi.IsForbidden(err) {
			return false, err
		}
		t.Warn("data_source_not_created", "Data source %s (%s) was not created: %v", d.Name, d.DBType, errMessage(err))
		return false, nil
	}
	p.Success("Created data source %s (%s) on the org.", d.Name, d.DBType)
	t.created = append(t.created, d.Name)
	return true, nil
}

// localDataSources is the repo's data_sources.yml here; nil when it has no
// such file.
func localDataSources(dir string) (*datasource.File, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	local := repo.Resolve(abs)
	if _, err := os.Stat(filepath.Join(local.ConfigDir, datasource.FileName)); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return datasource.Load(local)
}
