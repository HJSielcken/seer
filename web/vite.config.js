import { defineConfig } from 'vite';
import preact from '@preact/preset-vite';

export default defineConfig({
  plugins: [preact()],
  build: { outDir: 'dist', emptyOutDir: false },
  // core/strings is shared with the Android app.
  server: { fs: { allow: ['..'] }, proxy: { '/api': 'http://localhost:8484' } },
});
