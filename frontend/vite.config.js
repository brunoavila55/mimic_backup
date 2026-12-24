import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  server: {
    port: 5173,
    proxy: {
      '/api': { target: 'http://localhost:3000', changeOrigin: false },
      '/static': { target: 'http://localhost:3000', changeOrigin: false },
      '/nodes/import': { target: 'http://localhost:3000', changeOrigin: false },
      '/nodes/export': { target: 'http://localhost:3000', changeOrigin: false },
      '/nodes/new': { target: 'http://localhost:3000', changeOrigin: false },
      '^/nodes/[^/]+/edit': { target: 'http://localhost:3000', changeOrigin: false },
      '/settings': {
        target: 'http://localhost:3000', changeOrigin: false,
        bypass(req) {
          const url = new URL(req.url, 'http://localhost')
          const legacyForm = url.searchParams.get('legacy') === '1' || /\/(new|edit)$/.test(url.pathname)
          if (req.method === 'GET' && req.headers.accept?.includes('text/html') && !legacyForm) return '/index.html'
        },
      },
    },
  },
  build: { outDir: 'dist', emptyOutDir: true },
  test: { environment: 'jsdom', globals: true, setupFiles: './src/test/setup.js' },
})
