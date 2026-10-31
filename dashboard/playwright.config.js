import { defineConfig } from '@playwright/test';

// Smoke test against a real agent in simulation mode (no cluster needed).
// Locally, PW_CHANNEL=chrome uses an installed Chrome instead of a downloaded browser.
const port = 8099;
export default defineConfig({
  testDir: 'tests',
  timeout: 60_000,
  use: {
    baseURL: `http://localhost:${port}`,
    channel: process.env.PW_CHANNEL || undefined,
    viewport: { width: 1400, height: 900 },
  },
  webServer: {
    command: `go run ../cmd/agent -simulate -node frr-nyc -chaos=false -addr :${port} -static dist`,
    url: `http://localhost:${port}/healthz`,
    timeout: 120_000,
    reuseExistingServer: !process.env.CI,
    // Build for the host even if the Go env defaults GOOS elsewhere.
    env: { ...process.env, GOOS: { win32: 'windows', darwin: 'darwin' }[process.platform] ?? 'linux' },
  },
});
