// The SDK entry a host runs to read a Data App's declaration (src/declaration), built as one classic
// script into the package's dist, and shipped as `@holistics/anfra-sdk/declaration.js`. The host
// hands it to anfra's engine (engine.NewAppDeclarationReader), so the declaration is read by the
// SDK version the host's Data Apps run. Not committed: it is built with the rest of dist.
import { build } from 'esbuild';

await build({
  entryPoints: ['src/declaration/index.ts'],
  outfile: 'dist/declaration.js',
  bundle: true,
  format: 'iife',
  globalName: '__anfraDeclaration',
  target: 'es2020',
  minify: true,
  // A definition's errors name the SDK's classes (`ValidationError`), as in a browser.
  keepNames: true,
  legalComments: 'none',
  logLevel: 'warning',
});
