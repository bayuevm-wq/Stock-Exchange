import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// Web memakai alamat relatif /api dan /ws; di dev dan preview, keduanya
// diteruskan ke backend.
const backend = process.env.BACKEND_URL ?? 'http://127.0.0.1:8080'
const proxy = {
  '/api': backend,
  '/ws': { target: backend, ws: true },
}

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],
  server: { proxy },
  preview: { proxy },
})
