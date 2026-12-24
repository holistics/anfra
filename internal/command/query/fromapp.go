package query

import (
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/shared/apperr"
)

// checkDataApp refuses a query from the Data App app on a dataset the Data App doesn't list, or in
// SQL, which reaches past datasets.
func (in QueryDefinition) checkDataApp(app *command.CallingApp) error {
	if in.Lang == "sql" {
		return apperr.New(errcode.DatasetNotListedInApp, "A Data App can only query the datasets it lists, in AQL, so it can't run SQL.")
	}
	return app.CheckDataset(in.Dataset)
}
