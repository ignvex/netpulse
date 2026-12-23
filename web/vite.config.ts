import { defineConfig } from 'vite';

export default defineConfig({
  base: '/',
  build: {
    outDir: '../internal/ui/dist',
    emptyOutDir: true,
    sourcemap: false,
    target: 'es2022',
    assetsInlineLimit: 0,
    cssCodeSplit: false,
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://127.0.0.1:9001',
        changeOrigin: false,
      },
    },
  },
});
