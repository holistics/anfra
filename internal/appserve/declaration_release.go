//go:build embed_sidecar

package appserve

import _ "embed"

// A release embeds the declaration bundle by its exact path, so it doesn't
// compile without one: a released anfra always has it (DeclarationBundle).
//
//go:embed dist/sdk/declaration.js
var releaseDeclarationBundle []byte //nolint:unused // here only so a release doesn't compile without the bundle
