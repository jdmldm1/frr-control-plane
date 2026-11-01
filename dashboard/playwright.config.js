import { defineConfig } from '@playwright/test';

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
    env: { ...process.env, GOOS: { win32: 'windows', darwin: 'darwin' }[process.platform] ?? 'linux' },
  },
});
