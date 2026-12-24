import { defineConfig } from 'vite';
import preact from '@preact/preset-vite';

// seer's own player for the TV, which seer serves at /play/tv/. An older
// Chromecast has an old browser.
export default defineConfig({
  root: 'tv',
  base: './',
  plugins: [preact()],
  build: { outDir: '../dist/tv', emptyOutDir: true, target: 'chrome72', modulePreload: false },
});
