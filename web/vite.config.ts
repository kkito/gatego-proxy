import { defineConfig } from 'vite'

export default defineConfig({
  appType: 'spa',
  build: {
    outDir: 'dist',
    assetsDir: 'assets',
  },
  server: {
    proxy: {
      '/api': 'http://localhost:4000',
    },
  },
})
