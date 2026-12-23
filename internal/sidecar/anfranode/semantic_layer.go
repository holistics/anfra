package anfranode

import "context"

// SLGenerateRequest selects the models to generate AML for: Tables of the
// ingested Postgres or Snowflake DataSource, each as a new model, or Models,
// the repo's existing table models, each from its table. Set Tables or Models,
// not both.
type SLGenerateRequest struct {
	Context    CatalogContext `json:"context"`
	DataSource string         `json:"dataSource,omitempty"`
	Tables     []string       `json:"tables,omitempty"`
	Models     []string       `json:"models,omitempty"`
}

// SLGeneratedModel is one model's generated AML file, which the caller writes.
type SLGeneratedModel struct {
	ModelName string `json:"modelName"`
	Path      string `json:"path"`
	Content   string `json:"content"`
	// Changed is whether Content differs from the file at Path. A new model's
	// file does not exist yet, so it is changed.
	Changed  bool     `json:"changed"`
	Warnings []string `json:"warnings"`
}

// SLGenerateResult is the generated models, in the order of the tables or
// models requested.
type SLGenerateResult struct {
	Models []SLGeneratedModel `json:"models"`
}

// SLGenerate generates the semantic layer's AML from the tables in the
// catalog, without writing the repo.
func (c *Client) SLGenerate(ctx context.Context, req SLGenerateRequest) (SLGenerateResult, error) {
	var result SLGenerateResult
	if err := req.Context.check(); err != nil {
		return result, err
	}

	err := c.Call(ctx, "sl.generate", req, &result)
	return result, err
}
