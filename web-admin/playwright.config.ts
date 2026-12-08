import { defineConfig, devices } from '@playwright/test'

// One happy-path authoring test (CLAUDE.md §5). By default the API is faked inside the
// browser, so only the Vite dev server runs. E2E_API=real sends the same test through the
// dev proxy to a running API (`make up && make backend-run`).
const port = Number(process.env.E2E_PORT ?? 5173)

export default defineConfig({
  testDir: './e2e',
  timeout: 60_000,
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? [['github'], ['list']] : 'list',
  use: {
    ...devices['Desktop Chrome'],
    baseURL: `http://localhost:${port}`,
    viewport: { width: 1400, height: 900 },
    trace: 'off',
    launchOptions: {
      // E2E_CHROMIUM points at an already installed browser instead of the downloaded one.
      executablePath: process.env.E2E_CHROMIUM || undefined,
      // MapLibre needs WebGL; headless machines have no GPU, so use the software renderer.
      args: ['--enable-unsafe-swiftshader'],
    },
  },
  webServer: {
    command: `npm run dev -- --port ${port} --strictPort`,
    url: `http://localhost:${port}`,
    reuseExistingServer: !process.env.CI,
    timeout: 60_000,
  },
})
