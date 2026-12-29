package templates

// Changeset is what an install adds to a repo. Writing it is the caller's.
type Changeset struct {
	// Files are the files to write, by slash-separated path in the repo.
	Files map[string][]byte
	// DataSources are the data sources to add, in order of name.
	DataSources []DataSource
}
