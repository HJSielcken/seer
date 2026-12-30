import { defineConfig } from 'vite';
import preact from '@preact/preset-vite';

// seer's own player for the TV, which is on GitHub Pages (.github/workflows/cast.yml).
// An older Chromecast has an old browser.
export default defineConfig({
  root: 'tv',
  base: './',
  plugins: [preact()],
  build: { outDir: '../dist-tv', emptyOutDir: true, target: 'chrome72', modulePreload: false,
    // Names that stay: a TV may keep index.html for ten minutes, and Pages has only the newest files.
    rollupOptions: { output: { entryFileNames: 'assets/[name].js', chunkFileNames: 'assets/[name].js', assetFileNames: 'assets/[name][extname]' } } },
});
