// Package dataapp reads what a Data App may ask of its repo from its definition's text: the datasets
// it lists. The ops hold every call from a Data App to it, whoever opened the app
// (command.Def.CheckCallOrigin).
package dataapp

import (
	"slices"

	"github.com/holistics/anfra/shared/repoformat"
)

// App is what a Data App may ask of its repo. Only Read makes one from a definition, so a host can
// keep and hand over an App, but not change what it allows. The zero App lists no dataset, so it
// allows nothing.
type App struct {
	datasets []string
}

// Read reads definition, a Data App's HTML. It runs none of it. Reading takes time and memory in
// proportion to the definition.
func Read(definition []byte) App {
	return App{datasets: repoformat.AppDatasets(definition)}
}

// Datasets is the datasets the app lists as the ones it uses (<meta name="anfra-datasets">), by
// name: all that it may use, whatever it declares.
func (a App) Datasets() []string { return slices.Clone(a.datasets) }

// Lists reports whether the app lists dataset.
func (a App) Lists(dataset string) bool { return slices.Contains(a.datasets, dataset) }
