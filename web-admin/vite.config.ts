import { configDefaults, defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'

// The API runs on :8080 (`make backend-run`). Proxying keeps the browser on one
// origin in development, so the backend needs no CORS setup yet.
const api = process.env.VITE_DEV_API ?? 'http://localhost:8080'

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: { '/v1': api, '/healthz': api },
    // contracts/map-schema.json is imported directly (single source of truth).
    fs: { allow: ['..'] },
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test-setup.ts'],
    // e2e/ holds the Playwright test (`npm run e2e`), not unit tests.
    exclude: [...configDefaults.exclude, 'e2e/**'],
  },
})
