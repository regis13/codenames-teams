import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

// The Go server gives dist/ as /web/ and index.html as the page.
export default defineConfig({
  base: '/web/',
  plugins: [react()],
  build: { modulePreload: { polyfill: false }, assetsInlineLimit: 0, chunkSizeWarningLimit: 1000 },
});
