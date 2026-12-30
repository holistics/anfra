package repoformat

// templateParamsScript is the <script> a definition writes its template params block in.
var templateParamsScript = dataScript{
	scriptType:  "application/anfra-template-params",
	name:        "template params block",
	emptyAdvice: `Write the names the app's code uses in it, such as { "fields": { "revenue": "orders.amount" } }`,
	fillAdvice:  "Write the value out",
}

// TemplateParams is the datasets, models, fields and values that a Data App's code uses, each by a
// key of the author's, from the definition's application/anfra-template-params script. The page's
// code reads them with Anfra.templateParams() (web/sdk/src/app/templateParams.ts), which takes the
// same keys.
//
// It gives the app access to nothing: AppDatasets says which datasets it may use.
type TemplateParams struct {
	Datasets map[string]string `json:"datasets"`
	Models   map[string]string `json:"models"`
	// Fields are fields and metrics, or AQL expressions.
	Fields map[string]string     `json:"fields"`
	Values map[string]NamedValue `json:"values"`

	*scriptValues `json:"-"`
}

// NamedValue is a value of a field. Field is a key of the block's Fields.
type NamedValue struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// ReadTemplateParams reads the template params block in a Data App definition's text, running
// nothing. It answers one of three things: nil and no issues for a definition that has none, nil
// and the issues for one that isn't right, or the template params block. It never answers part of
// one.
func ReadTemplateParams(content []byte) (*TemplateParams, []AppIssue) {
	b := &TemplateParams{}
	values, issues := templateParamsScript.read(content, b)
	if values == nil {
		return nil, issues
	}
	b.scriptValues = values
	if issues := b.check(); len(issues) > 0 {
		return nil, issues
	}
	return b, nil
}

// check is what's wrong with b beyond its format. The SDK refuses the same.
func (b *TemplateParams) check() []AppIssue {
	mistakes := scriptMistakes{script: templateParamsScript, values: b.scriptValues}
	for _, section := range []struct {
		key   string
		names map[string]string
	}{{"datasets", b.Datasets}, {"models", b.Models}, {"fields", b.Fields}} {
		for _, key := range names(section.names) {
			if section.names[key] == "" {
				mistakes.add([]string{section.key, key}, "is empty. Write the name it stands for")
			}
		}
	}
	for _, key := range names(b.Values) {
		path := []string{"values", key}
		if _, given := b.at("values", key, "value"); !given {
			mistakes.add(path, "has no value")
		}
		if _, given := b.at("values", key, "field"); !given {
			mistakes.add(path, "has no field. Name the key in fields of the field it's a value of")
		} else if field := b.Values[key].Field; !b.hasField(field) {
			mistakes.add([]string{"values", key, "field"}, "is %q, which isn't a key in fields. Write the key of the field it's a value of", field)
		}
	}
	return mistakes.issues()
}

func (b *TemplateParams) hasField(key string) bool {
	_, ok := b.Fields[key]
	return ok
}
