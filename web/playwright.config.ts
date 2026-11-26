import { defineConfig, devices } from '@playwright/test';

// Runs against the real binary in demo mode (built by `make e2e`), which
// serves the embedded UI and talks to its in-process fakes. Tests never mock
// or intercept network requests.
//
// Two servers start: one for the desktop tests, which share it in order, and
// a fresh one for the phone journey, which needs its own unused setup link
// and demo chat script.
const port = Number(process.env.E2E_PORT ?? 4180);
const phonePort = port + 1;
const url = (p: number) => `http://127.0.0.1:${p}`;
export const serverLog = 'e2e/.server.log';
export const phoneServerLog = 'e2e/.server-phone.log';

// The log goes to a file so the sign-in tests can read the setup link.
const demoServer = (p: number, log: string) => ({
	command: `exec ../bin/mithrandir --demo > ${log} 2>&1`,
	url: `${url(p)}/readyz`,
	env: { MITHRANDIR_SERVER_ADDRESS: `127.0.0.1:${p}` },
	reuseExistingServer: false,
	stdout: 'pipe' as const,
	timeout: 30_000
});

export default defineConfig({
	testDir: './e2e',
	forbidOnly: !!process.env.CI,
	retries: 0,
	reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
	use: {
		trace: 'retain-on-failure',
		launchOptions: process.env.PLAYWRIGHT_CHROMIUM_PATH
			? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_PATH }
			: {}
	},
	projects: [
		{
			name: 'chromium',
			testIgnore: /journey\.spec\.ts/,
			use: { ...devices['Desktop Chrome'], baseURL: url(port) }
		},
		{
			// A 390px-wide phone, the narrowest width the spec promises.
			name: 'phone',
			testMatch: /journey\.spec\.ts/,
			use: {
				...devices['Desktop Chrome'],
				baseURL: url(phonePort),
				viewport: { width: 390, height: 844 },
				isMobile: true,
				hasTouch: true
			}
		}
	],
	webServer: [demoServer(port, serverLog), demoServer(phonePort, phoneServerLog)]
});
