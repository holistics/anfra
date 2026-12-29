package templates

// Changeset is what an install adds to a repo. Writing it is the caller's.
type Changeset struct {
	// Files are the files to write, by slash-separated path in the repo.
	Files map[string][]byte
	// DataSources are the data sources to add, in order of name.
	DataSources []DataSource
	// Unmapped are the names the installed apps still use as the template has
	// them, in order of app and line.
	Unmapped []Unmapped
	// InCode are the template's names that the apps' code writes, in order of
	// app and line.
	InCode []CodeName
	// Values are the values of the repo's that the apps now hold in place of
	// the template's, in order of app, field and value. Whoever can open an
	// app can read them.
	Values []MappedValue
	// modeling is the template's modeling compiled alone, which Resolve
	// compares with the repo's.
	modeling *compiled
}

// MappedValue is a value of the template's that an installed app holds
// another value in place of: Target, the repo's.
type MappedValue struct {
	Name
	Target string `json:"target"`
	App    string `json:"app"`
}
