// Package dataapp reads what a Data App may ask of its repo from its definition's text: the datasets
// it lists, and the app it declares. The ops hold every call from a Data App to it, whoever opened the
// app (command.Def.CheckCallOrigin).
package dataapp

import (
	"slices"

	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/repoformat"
)

// App is what a Data App may ask of its repo. Read makes one from a definition, and a host can save
// it as JSON and load it again. The JSON is for the anfra version that wrote it: another may read
// the same definition differently, so it reads the definition again. The zero App lists no dataset,
// so it allows nothing.
type App struct{ read contents }

// contents is what Read finds in a definition, and an App's JSON.
type contents struct {
	Datasets []string              `json:"datasets"`
	Declared *appdeclaration.App   `json:"declared,omitempty"`
	Mistakes []repoformat.AppIssue `json:"mistakes"`
	Mixed    bool                  `json:"mixed"`
}

// MarshalJSON is a as JSON, to save.
func (a App) MarshalJSON() ([]byte, error) { return jsonkit.Marshal(a.read) }

// UnmarshalJSON loads what MarshalJSON wrote. It refuses a member it doesn't know, which may be a
// limit it wouldn't apply.
func (a *App) UnmarshalJSON(b []byte) error {
	var read contents
	if err := jsonkit.UnmarshalStrict(b, &read); err != nil {
		return err
	}
	a.read = read
	return nil
}

// Read reads definition, a Data App's HTML. It runs none of it. Reading takes time and memory in
// proportion to the definition.
func Read(definition []byte) App {
	read := contents{Datasets: repoformat.AppDatasets(definition)}
	read.Declared, read.Mistakes = appdeclaration.ReadText(definition)
	read.Mixed, _ = repoformat.AppIsMixed(definition)
	return App{read}
}

// Datasets is the datasets the app lists as the ones it uses (<meta name="anfra-datasets">), by
// name: all that it may use, whatever it declares.
func (a App) Datasets() []string { return slices.Clone(a.read.Datasets) }

// Lists reports whether the app lists dataset.
func (a App) Lists(dataset string) bool { return slices.Contains(a.read.Datasets, dataset) }

// DeclarationMistakes are what's wrong in the app declaration. With any, none of the page's queries
// may run, those of apps its code makes included, until they're fixed.
func (a App) DeclarationMistakes() []repoformat.AppIssue { return slices.Clone(a.read.Mistakes) }

// DeclarationFor is the declaration that a query from the page's app named name is held to, or nil
// when it's held to none and may be any AQL. The name is the page's word, so it only matters in a
// mixed page:
//
//   - A page that declares no app is held to nothing.
//   - A page that declares one is held to it whatever the name, so its code can't escape it.
//   - A mixed page is held to it only under the declared app's name.
func (a App) DeclarationFor(name string) *appdeclaration.App {
	if a.read.Declared == nil || a.read.Mixed && a.read.Declared.Name != name {
		return nil
	}
	return a.read.Declared
}

// Declared is the app that the page declares, or nil when it declares none or its declaration has a
// mistake.
func (a App) Declared() *appdeclaration.App { return a.read.Declared }

// PartialDataset is d cut down to the fields and metrics that the controls the app declares use, for a
// reader who may run its declared queries without querying d themselves. It's marked partial. ok is
// false when nothing the app declares uses d, or d failed to compile.
func (a App) PartialDataset(d anfranode.ShowDataset) (cut anfranode.ShowDataset, ok bool) {
	if a.read.Declared == nil {
		return anfranode.ShowDataset{}, false
	}
	return a.read.Declared.PartialDataset(d)
}
