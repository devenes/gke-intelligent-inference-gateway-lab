import { defineConfig, devices } from '@playwright/test';

const liveBaseURL = process.env.PLAYWRIGHT_BASE_URL;

export default defineConfig({
  testDir: './e2e',
  fullyParallel: false,
  retries: 0,
  workers: 1,
  reporter: 'list',
  use: {
    baseURL: liveBaseURL || 'http://127.0.0.1:15173',
    trace: 'on-first-retry',
    screenshot: 'on',
  },
  projects: [
    {
      name: 'chromium',
      use: { ...devices['Desktop Chrome'] },
    },
  ],
  webServer: liveBaseURL
    ? undefined
    : [
        {
          command: 'OBSERVER_MOCK_MODE=true OBSERVER_LISTEN_ADDR=:18080 go run ./cmd/observer',
          cwd: '../api',
          url: 'http://127.0.0.1:18080/healthz',
          reuseExistingServer: true,
          timeout: 30000,
        },
        {
          command: 'VITE_API_PROXY_TARGET=http://127.0.0.1:18080 pnpm vite --port 15173 --host 127.0.0.1',
          url: 'http://127.0.0.1:15173',
          reuseExistingServer: true,
          timeout: 30000,
        },
      ],
});
