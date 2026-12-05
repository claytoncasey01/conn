import { defineConfig } from 'vite'
import { svelte } from '@sveltejs/vite-plugin-svelte'

export default defineConfig({
  plugins: [svelte()],
  server: {
    port: Number(process.env.CONN_DEV_PORT ?? 5173),
    // changeOrigin false keeps the Host the page used, the Origin the API's gate accepts.
    proxy: { '/api': { target: process.env.CONN_DEV_API ?? 'http://127.0.0.1:7777', changeOrigin: false, ws: true } },
  },
  build: { outDir: 'dist', target: 'es2022' },
})
