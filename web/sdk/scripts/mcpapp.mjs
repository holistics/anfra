// The page a chat app shows a Data App in (src/mcpapp), built into one HTML file and shipped as
// `@holistics/anfra-sdk/mcp-app.html`. A chat app reads the page as text and has no server to load
// the rest from, so its script and styles are inline. Built from dist, so it runs after tsup.
import { readFile, writeFile } from 'node:fs/promises';
import { build } from 'esbuild';

const result = await build({
  entryPoints: ['src/mcpapp/page.ts'],
  bundle: true,
  format: 'iife',
  target: 'es2022',
  minify: true,
  // The bridge recognizes another SDK copy's errors by their class names.
  keepNames: true,
  legalComments: 'none',
  logLevel: 'warning',
  write: false,
  // tsconfig.json points the SDK's own names at its source, which only tsup can build.
  tsconfigRaw: {},
});

const design = await Promise.all(['tokens', 'type', 'components'].map((name) => (
  readFile(new URL(import.meta.resolve(`@holistics/anfra-design/${name}.css`)), 'utf8'))));
const styles = await build({ stdin: { contents: design.join('\n'), loader: 'css' }, minify: true, write: false });

// Inside <script>, these would end it or change how the rest is parsed.
const script = result.outputFiles[0].text.replace(/<\/script/gi, '<\\/script').replace(/<!--/g, '<\\!--');
const html = (await readFile('src/mcpapp/page.html', 'utf8'))
  .replace('/* styles */', () => styles.outputFiles[0].text)
  .replace('/* script */', () => script);
await writeFile('dist/mcp-app.html', html);
