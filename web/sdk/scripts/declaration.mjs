// The SDK entry anfra runs to read a Data App's declaration (src/declaration), built as one classic
// script into the Go package that embeds it (internal/appdeclaration), so an SDK change reaches the
// declaration in the same build. Committed there, so `go build` alone works: web-static checks
// that it is fresh.
import { build } from 'esbuild';

await build({
  entryPoints: ['src/declaration/index.ts'],
  outfile: '../../internal/appdeclaration/sdk.js',
  bundle: true,
  format: 'iife',
  globalName: '__anfraDeclaration',
  target: 'es2020',
  minify: true,
  // A definition's errors name the SDK's classes (`ValidationError`), as in a browser.
  keepNames: true,
  legalComments: 'none',
  logLevel: 'warning',
  // The declaration never reads the SDK's version, and a release bumps it without rebuilding this
  // file: carrying it would leave the committed sdk.js stale after every release.
  plugins: [{
    name: 'no-version',
    setup(b) {
      b.onResolve({ filter: /\/package\.json$/ }, () => ({ path: 'version', namespace: 'no-version' }));
      b.onLoad({ filter: /.*/, namespace: 'no-version' }, () => ({ contents: 'export const version = "0.0.0";' }));
    },
  }],
});
