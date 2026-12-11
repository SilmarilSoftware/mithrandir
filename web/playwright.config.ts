import { randomBytes } from 'node:crypto';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { defineConfig, devices, type PlaywrightTestConfig } from '@playwright/test';

// Runs against the real binary in demo mode (built by `make e2e`), which
// serves the embedded UI and talks to its in-process fakes. Tests never mock
// or intercept network requests.
//
// Seven demo servers start: one for the desktop tests, which share it in
// order, a fresh one for the phone journey, which needs to set up its own
// demo and its own demo chat script, a fresh one where only the demo owner
// can set the demo up, a fresh one for each run of the shared-user
// journey, on the desktop and on the phone, a fresh one whose fake Plex
// gains a second movie library, and a fresh one where setup offers what was
// made in Plex. One more runs outside demo mode with no settings at all,
// signing in through a fakeplex binary.
const port = Number(process.env.E2E_PORT ?? 4180);
const phonePort = port + 1;
const demoLoginPort = port + 2;
export const url = (p: number) => `http://127.0.0.1:${p}`;
export const serverLog = 'e2e/.server.log';
export const phoneServerLog = 'e2e/.server-phone.log';
const demoLoginServerLog = 'e2e/.server-demo-login.log';
const twoLibrariesPort = port + 5;
export const twoLibrariesServerLog = 'e2e/.server-two-libraries.log';
const adoptPort = port + 6;
export const adoptServerLog = 'e2e/.server-adopt.log';
const zeroConfigPort = port + 7;
export const zeroConfigServerLog = 'e2e/.server-zero-config.log';
const zeroConfigPlex = `127.0.0.1:${port + 12}`;
/** The shared-user journey's own server in each project that runs it. */
export const sharedServers: Record<string, { port: number; log: string }> = {
	chromium: { port: port + 3, log: 'e2e/.server-shared.log' },
	phone: { port: port + 4, log: 'e2e/.server-shared-phone.log' }
};

// The log goes to a file so the tests can read what the server logged, such
// as its fake Plex URL.
const demoServer = (p: number, log: string) => ({
	command: `exec ../bin/mithrandir --demo > ${log} 2>&1`,
	url: `${url(p)}/readyz`,
	env: { MITHRANDIR_SERVER_ADDRESS: `127.0.0.1:${p}` },
	reuseExistingServer: false,
	stdout: 'pipe' as const,
	timeout: 30_000
});

// PLEX_REAL=1 (`make e2e-plex-real`, run by plex-real.yml and the harness's
// plex-journey suite) swaps all of the above for the real-Plex journey: the
// built binary, not in demo mode, signed in to plex.tv and the Railway test
// server as the test owner, with fakellm or a real Ollama as its model
// (docs/testing.md, "Real Plex").
const plexReal = process.env.PLEX_REAL === '1';
const plexRealPort = port + 10;
export const plexRealServerLog = 'e2e/.server-plex-real.log';
const fakellmAddress = `127.0.0.1:${port + 11}`;
/** Where the real-Plex journey's fakellm listens, for its provider form. */
export const fakellmURL = `http://${fakellmAddress}`;
// The harness's plex-journey suite sets PLEX_REAL_OLLAMA_URL to its private
// Ollama: the journey then uses that real model and no fakellm starts.
const realModel = !!process.env.PLEX_REAL_OLLAMA_URL;

export default defineConfig({
	testDir: './e2e',
	...(plexReal ? plexRealConfig() : demoConfig())
});

/** The real-Plex journey: one desktop project, screenshots only, no traces. */
function plexRealConfig(): PlaywrightTestConfig {
	return {
		forbidOnly: !!process.env.CI,
		retries: 0,
		// No HTML report: only the screenshots leave the job.
		reporter: 'list',
		use: {
			trace: 'off',
			video: 'off',
			screenshot: 'only-on-failure',
			launchOptions: process.env.PLAYWRIGHT_CHROMIUM_PATH
				? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_PATH }
				: {}
		},
		projects: [
			{
				name: 'plex-real',
				testMatch: /plex-real\.spec\.ts/,
				use: { ...devices['Desktop Chrome'], baseURL: url(plexRealPort) }
			}
		],
		webServer: [
			...(realModel
				? []
				: [
						{
							command: `exec ../bin/fakellm -addr ${fakellmAddress} -script ../testdata/fakellm/plex-real-categorize.json`,
							url: `${fakellmURL}/api/tags`,
							reuseExistingServer: false,
							timeout: 30_000
						}
					]),
			{
				command: `exec ../bin/mithrandir > ${plexRealServerLog} 2>&1`,
				url: `${url(plexRealPort)}/readyz`,
				env: {
					MITHRANDIR_SERVER_ADDRESS: `127.0.0.1:${plexRealPort}`,
					MITHRANDIR_SERVER_PUBLIC_URL: url(plexRealPort),
					// A fresh key and database each run: nothing outlives the job.
					MITHRANDIR_DEPLOYMENT_KEY: randomBytes(32).toString('base64'),
					MITHRANDIR_DATABASE_PATH: join(mkdtempSync(join(tmpdir(), 'mithrandir-plex-real-')), 'db')
				},
				reuseExistingServer: false,
				timeout: 30_000
			}
		]
	};
}

function demoConfig(): PlaywrightTestConfig {
	return {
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
				testIgnore: /(journey|demo-login|plex-real|two-libraries|adopt|zero-config)\.spec\.ts/,
				use: { ...devices['Desktop Chrome'], baseURL: url(port) }
			},
			{
				// A 390px-wide phone, the narrowest width docs/ui.md promises.
				name: 'phone',
				testMatch: /(journey|shared)\.spec\.ts/,
				use: {
					...devices['Desktop Chrome'],
					baseURL: url(phonePort),
					viewport: { width: 390, height: 844 },
					isMobile: true,
					hasTouch: true
				}
			},
			{
				name: 'demo-login',
				testMatch: /demo-login\.spec\.ts/,
				use: { ...devices['Desktop Chrome'], baseURL: url(demoLoginPort) }
			},
			{
				name: 'two-libraries',
				testMatch: /two-libraries\.spec\.ts/,
				use: { ...devices['Desktop Chrome'], baseURL: url(twoLibrariesPort) }
			},
			{
				name: 'adopt',
				testMatch: /adopt\.spec\.ts/,
				use: { ...devices['Desktop Chrome'], baseURL: url(adoptPort) }
			},
			{
				name: 'zero-config',
				testMatch: /zero-config\.spec\.ts/,
				use: { ...devices['Desktop Chrome'], baseURL: url(zeroConfigPort) }
			}
		],
		webServer: [
			demoServer(port, serverLog),
			demoServer(phonePort, phoneServerLog),
			demoServer(demoLoginPort, demoLoginServerLog),
			demoServer(twoLibrariesPort, twoLibrariesServerLog),
			demoServer(adoptPort, adoptServerLog),
			...Object.values(sharedServers).map((s) => demoServer(s.port, s.log)),
			// fakeplex plays plex.tv and approves every PIN on its first poll.
			{
				command: `exec ../bin/fakeplex -addr ${zeroConfigPlex} -fixture ../testdata/fakeplex/small.json -auto-authorize`,
				url: `http://${zeroConfigPlex}/identity`,
				reuseExistingServer: false,
				timeout: 30_000
			},
			// Not demo mode, and no public URL or deployment key: only where to
			// listen, a fresh database, and, in test mode, the fake plex.tv.
			{
				command: `exec ../bin/mithrandir > ${zeroConfigServerLog} 2>&1`,
				url: `${url(zeroConfigPort)}/readyz`,
				env: {
					MITHRANDIR_SERVER_ADDRESS: `127.0.0.1:${zeroConfigPort}`,
					MITHRANDIR_DATABASE_PATH: join(
						mkdtempSync(join(tmpdir(), 'mithrandir-zero-config-')),
						'db'
					),
					MITHRANDIR_TEST_MODE: '1',
					MITHRANDIR_TESTING_PLEX_TV_URL: `http://${zeroConfigPlex}`
				},
				reuseExistingServer: false,
				timeout: 30_000
			}
		]
	};
}
