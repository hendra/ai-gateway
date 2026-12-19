import { defineConfig } from 'vite'

export default defineConfig({
  base: '/dashboard/',
  server: {
    proxy: {
      '/v1': 'http://127.0.0.1:8080',
      '/healthz': 'http://127.0.0.1:8080',
      '/metrics': 'http://127.0.0.1:8080'
    }
  },
  build: {
    outDir: 'dist'
  }
})
