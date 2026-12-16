/// <reference types="vitest/config" />
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { defineConfig, type Plugin } from 'vite';
import vue from '@vitejs/plugin-vue';
import tailwindcss from '@tailwindcss/vite';

// Built (`pnpm build`), it lands where the anfra binary embeds it, and anfra serve serves it below
// /appserve/. Under `vite dev` it is served at the root with hot reload, and everything else goes to
// a running `anfra serve` (ANFRA_SERVE_URL, else the default address).
const serve = process.env.ANFRA_SERVE_URL || 'http://127.0.0.1:7878';
// Where the dev server listens: make dev's anfra serve redirects its pages here (the Makefile sets
// it), so it must not move to another port when this one is taken.
const dev = new URL(process.env.ANFRA_APPSERVE_DEV_URL || 'http://127.0.0.1:5173');

// The SDK's declaration bundle, built beside the pages so it's the SDK version they run. anfra serve
// reads the Data Apps' declarations with it (--restrict-to=using-data-app-datasets), and doesn't
// serve it: only assets/ is served. The SDK is built first (pnpm build:web), so a missing bundle
// fails the build.
function declarationBundle (): Plugin {
  return {
    name: 'anfra-declaration-bundle',
    apply: 'build',
    generateBundle () {
      const path = createRequire(import.meta.url).resolve('@holistics/anfra-sdk/declaration.js');
      this.emitFile({ type: 'asset', fileName: 'sdk/declaration.js', source: readFileSync(path) });
    },
  };
}

export default defineConfig(({ command }) => ({
  base: command === 'build' ? '/appserve/' : '/',
  // Tailwind, for the shadcn-vue components in src/components/ui (taken from anfra Cloud) and the
  // utilities beside them; `@` is src, as those components import it.
  plugins: [vue(), tailwindcss(), declarationBundle()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  build: {
    outDir: '../../internal/appserve/dist',
    emptyOutDir: true,
  },
  // The components' tests mount them, so every test runs in a DOM.
  test: { environment: 'jsdom' },
  server: {
    host: dev.hostname,
    port: Number(dev.port) || 5173,
    strictPort: true,
    proxy: {
      '/api': serve,
      '/appserve': serve,
    },
  },
}));
