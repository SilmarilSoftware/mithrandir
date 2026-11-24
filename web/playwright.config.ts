import { defineConfig, devices } from '@playwright/test';

// Runs against the real binary in demo mode (built by `make e2e`), which
// serves the embedded UI and talks to its in-process fakes. Tests never mock
// or intercept network requests.
const port = Number(process.env.E2E_PORT ?? 4180);
const baseURL = `http://127.0.0.1:${port}`;
export const serverLog = 'e2e/.server.log';

export default defineConfig({
	testDir: './e2e',
	forbidOnly: !!process.env.CI,
	retries: 0,
	reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
	use: {
		baseURL,
		trace: 'retain-on-failure',
		launchOptions: process.env.PLAYWRIGHT_CHROMIUM_PATH
			? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_PATH }
			: {}
	},
	projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
	webServer: {
		// The log goes to a file so the sign-in tests can read the setup link.
		command: `exec ../bin/mithrandir --demo > ${serverLog} 2>&1`,
		url: `${baseURL}/readyz`,
		env: { MITHRANDIR_SERVER_ADDRESS: `127.0.0.1:${port}` },
		reuseExistingServer: false,
		stdout: 'pipe',
		timeout: 30_000
	}
});
