import { defineConfig } from 'vite';
import preact from '@preact/preset-vite';
import { sentryVitePlugin } from '@sentry/vite-plugin';

// With a token (in CI) the source maps go to Sentry, and not into seer.
const authToken = process.env.SENTRY_AUTH_TOKEN;
const sentry = authToken && sentryVitePlugin({
  org: 'theharmen', project: 'seer', authToken, telemetry: false,
  release: { name: process.env.VITE_VERSION, create: false, finalize: false, inject: false },
  sourcemaps: { delete: true },
  // Without readable stack traces there is still a seer.
  errorHandler: (err) => console.warn(`The source maps are not in Sentry: ${err.message}`),
});

export default defineConfig({
  plugins: [preact(), sentry],
  // An LG TV with webOS 24 has Chrome 108, and Vite's own choice goes up with every major version.
  build: { target: ['chrome107', 'edge107', 'firefox104', 'safari16'], outDir: 'dist', emptyOutDir: false, sourcemap: authToken ? 'hidden' : false },
  // core/strings is shared with the Android app.
  server: { fs: { allow: ['..'] }, proxy: { '/api': 'http://localhost:8484' } },
});
