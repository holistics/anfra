// The SDK entry anfra runs to read a Data App's declaration (src/declaration), built as one classic
// script into the Go package that embeds it (shared/declaration), so an SDK change reaches the
// declaration in the same build. Committed there, so `go build` alone works: web-static checks
// that it is fresh.
import { build } from 'esbuild';

await build({
  entryPoints: ['src/declaration/index.ts'],
  outfile: '../../shared/declaration/sdk.js',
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
