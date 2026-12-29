package repoformat

// SharedDir and SharedAppsDir are the folders a new repo keeps for the work the
// whole team changes: models and datasets, and Data Apps. An org's server
// shares both with everyone in the org when it creates the org's repo.
const (
	SharedDir     = "shared"
	SharedAppsDir = AppsDir + "/shared"
)

// StartingFile is a file every new repo starts with.
type StartingFile struct {
	Path    string
	Content string
}

// StartingFiles keep SharedDir and SharedAppsDir in a repo while they're empty.
// A publish carries them, so they need content that the repo's format accepts,
// and they define nothing.
//
// `anfra init` writes them, and an org's server puts them in the org's new repo,
// with this very content. So a folder that init set up already holds what the
// org's repo starts with, and its first publish has nothing to pull.
var StartingFiles = []StartingFile{
	{Path: SharedDir + "/README.aml", Content: `// This folder holds the models and datasets that your whole team works on.
//
// When you publish to an anfra organization, this folder is shared with everyone
// in it by default, as far as each person's role allows. Analysts can add and
// change anything in it, and Explorers can query its datasets. Outside this
// folder, people can use only what an Admin shares with them.
//
// This file defines nothing. It keeps the folder in the repo while it's empty.
`},
	{Path: SharedAppsDir + "/README.md", Content: `# Shared Data Apps

This folder holds the Data Apps that your whole team works on.

When you publish to an anfra organization, this folder is shared with everyone in it by default, as far as each person's role allows. Analysts can add and change any Data App in it, and Explorers can open them. Outside this folder, people can use only the Data Apps an Admin shares with them.

This file keeps the folder in the repo while it's empty.
`},
}
