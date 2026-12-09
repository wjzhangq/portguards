import { writeFileSync } from 'node:fs'
import { fileURLToPath, URL } from 'node:url'
import { defineConfig, type Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'

const outDir = fileURLToPath(new URL('../internal/webui/dist', import.meta.url))
const backend = process.env.PORTGUARD_BACKEND ?? 'http://127.0.0.1:8080'

// emptyOutDir wipes the tracked .keep placeholder; put it back after the build.
const keepFile: Plugin = {
  name: 'portguard-keep',
  closeBundle() {
    writeFileSync(`${outDir}/.keep`, '')
  },
}

export default defineConfig({
  plugins: [vue(), keepFile],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  build: {
    outDir,
    emptyOutDir: true,
    chunkSizeWarningLimit: 1500,
  },
  server: {
    proxy: {
      '/api': { target: backend, changeOrigin: false },
      '/ws': { target: backend, ws: true },
    },
  },
})
