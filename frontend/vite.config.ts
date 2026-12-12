import { fileURLToPath } from 'node:url'
import { defineConfig, loadEnv } from 'vite'
import vue from '@vitejs/plugin-vue'

const root = fileURLToPath(new URL('.', import.meta.url))

export default defineConfig(({ mode }) => {
  const { VITE_API_TARGET = 'http://127.0.0.1:8080' } = loadEnv(mode, root)
  const proxy = Object.fromEntries(
    ['/api', '/assets/uploads', '/assets/avatar-blue-anime.png', '/rss.xml', '/sitemap.xml', '/robots.txt']
      .map(path => [path, { target: VITE_API_TARGET, changeOrigin: true }]),
  )
  return {
    plugins: [vue({ template: { transformAssetUrls: { includeAbsolute: false } } })],
    build: {
      rollupOptions: {
        output: {
          manualChunks(id) {
            if (id.includes('/node_modules/@lezer/')) return 'editor-grammar'
          },
        },
      },
    },
    server: { port: 5173, strictPort: true, fs: { strict: true, allow: [root] }, proxy },
    preview: { proxy },
  }
})
