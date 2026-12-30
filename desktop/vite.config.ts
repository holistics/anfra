/// <reference types="vitest/config" />
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';
import vue from '@vitejs/plugin-vue';
import tailwindcss from '@tailwindcss/vite';

// The app's page, which src/main/appPage.ts serves on app://. esbuild builds the other two parts,
// the main process and the preload (package.json's build:main).
export default defineConfig({
  root: 'src/page',
  plugins: [vue(), tailwindcss()],
  // `@` is appserve's src: the page uses its components, theme and utilities, so the two look the
  // same. The desktop app's own files import each other by relative path.
  resolve: { alias: { '@': fileURLToPath(new URL('../web/appserve/src', import.meta.url)) } },
  build: {
    outDir: '../../dist/page',
    emptyOutDir: true,
    // An inlined font or image would be a data: URL, which the page's content policy blocks.
    assetsInlineLimit: 0,
  },
  test: { root: '.', environment: 'node' },
});
