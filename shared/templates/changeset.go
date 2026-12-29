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
	// modeling is the template's modeling compiled alone, which Resolve
	// compares with the repo's.
	modeling *compiled
}
