package appserve

import "io/fs"

// declarationBundlePath is where the pages' build puts the SDK's declaration
// bundle, in dist/. Not served: only assets/ is.
const declarationBundlePath = "dist/sdk/declaration.js"

// DeclarationBundle is the SDK's declaration bundle
// (@holistics/anfra-sdk/declaration.js) the pages were built with, which reads
// the Data Apps' declarations by the SDK version they run. False when this
// anfra was built without it, as it is without its pages.
func DeclarationBundle() ([]byte, bool) {
	b, err := fs.ReadFile(dist, declarationBundlePath)
	return b, err == nil && len(b) > 0
}
