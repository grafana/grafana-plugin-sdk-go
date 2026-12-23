import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// `npm run dev` serves the UI with hot reload and sends API calls to a running
// `grafana-plugin-sdk dev` on its default address.
export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      '/api': 'http://localhost:7700',
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    // Fixed names, so the committed dist changes only when its content does.
    rollupOptions: {
      input: { index: 'index.html', swagger: 'swagger/index.html' },
      output: {
        entryFileNames: 'assets/[name].js',
        chunkFileNames: 'assets/[name].js',
        assetFileNames: 'assets/[name][extname]',
      },
    },
  },
});
