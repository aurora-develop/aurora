import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'
const cwd = dirname(fileURLToPath(import.meta.url))
export default defineConfig({
  plugins: [react(), tailwindcss()],
  base: '/chatgptclone/',
  resolve: { alias: { '@': resolve(cwd, 'src') } },
  build: { outDir: 'dist', emptyOutDir: true, target: 'es2022', cssCodeSplit: false },
})
