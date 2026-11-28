import { expect, test, type Page } from '@playwright/test';
import { fakellmURL, plexRealServerLog } from '../playwright.config';
import { setupLink } from './demo';

// The owner's journey against the real Plex test server on Railway
// (docs/specs/real-plex-test-env.md, "Browser journey"): the built binary,
// not in demo mode, with fakellm as its model. The owner signs in through the
// setup link, connects the test server, which syncs and auto-categorizes,
// adds the Keaton collection to Plex, and Plex holds it. Only plex-real.yml
// runs it (`make e2e-plex-real`), nightly and on demand.
//
// The owner's plex.tv token comes from the environment. It goes only to
// plex.tv's own web app (to approve the sign-in) and to the test server from
// this process: never into Mithrandir's page, a log line or an error message.

const ownerToken = process.env.PLEX_TEST_OWNER_TOKEN ?? '';
const serverName = process.env.PLEX_TEST_SERVER || 'mithrandir-test';
const plexURL = (
	process.env.PLEX_TEST_URL || 'https://plex-test-production.up.railway.app'
).replace(/\/$/, '');
// Everything the journey makes in Plex carries this prefix, so the seeder's
// stale cleanup removes it if a run dies before its own cleanup. "journey"
// keeps it apart from the contract suites, which run alongside it.
const runPrefix = `mithrandir-test-${process.env.GITHUB_RUN_ID ?? 'local'}-journey-`;
const collectionTitle = `${runPrefix}keaton`;

const plexApp = 'https://app.plex.tv';

/**
 * Approves the sign-in on Plex's own page (the spec's second way): the popup
 * Mithrandir opened loads app.plex.tv signed in as the owner, the way Plex
 * Web keeps a session (its `myPlexAccessToken`), and accepts there. No
 * password, and the token stays on Plex's origin, never Mithrandir's page.
 */
async function approveOnPlex(popup: Page, authURL: string) {
	// Any page on Plex's origin gives the session somewhere to live.
	await popup.goto(`${plexApp}/robots.txt`);
	await popup.evaluate((token) => {
		localStorage.setItem('myPlexAccessToken', token);
		localStorage.setItem('clientID', 'mithrandir-plex-real-journey');
	}, ownerToken);
	// PROBE (temporary): why Plex's page renders nothing.
	popup.on('console', (m) => {
		if (m.type() === 'error' || m.type() === 'warning')
			console.log(`PROBE console ${m.type()}: ${m.text().slice(0, 200)}`);
	});
	popup.on('pageerror', (e) => console.log(`PROBE pageerror: ${e.message.slice(0, 200)}`));
	popup.on('requestfailed', (r) =>
		console.log(`PROBE failed ${r.url().split('?')[0].slice(0, 120)} ${r.failure()?.errorText}`)
	);
	popup.on('response', (r) => {
		if (r.status() >= 400)
			console.log(`PROBE ${r.status()} ${r.url().split('?')[0].slice(0, 120)}`);
	});
	await popup.goto(authURL);
	// PROBE (temporary): what Plex's page offers a signed-in owner.
	for (const wait of [5_000, 10_000, 20_000]) {
		await popup.waitForTimeout(wait);
		if (popup.isClosed()) {
			console.log('PROBE popup closed by itself');
			return;
		}
		const seen = await popup.evaluate(() => ({
			path: location.pathname,
			title: document.title,
			keys: Object.keys(localStorage),
			controls: [...document.querySelectorAll('button, a, [role=button], input')]
				.map(
					(e) =>
						`${e.tagName}:${(e.textContent || e.getAttribute('aria-label') || e.getAttribute('type') || '').trim().slice(0, 40)}`
				)
				.slice(0, 30),
			text: document.body.innerText.replace(/\S+@\S+/g, '<email>').slice(0, 400),
			ua: navigator.userAgent,
			iframes: document.querySelectorAll('iframe').length,
			elements: document.querySelectorAll('#plex *').length,
			content: (document.getElementById('plex')?.textContent ?? '')
				.replace(/\S+@\S+/g, '<email>')
				.slice(0, 400)
		}));
		console.log(`PROBE ${JSON.stringify(seen)}`);
	}
	const accept = popup.getByRole('button', { name: /accept|allow|approve|continue/i });
	if ((await accept.count()) > 0) {
		console.log('PROBE clicking', await accept.first().innerText());
		await accept.first().click();
	}
}

/** Calls the test server's API as the owner. */
async function plexServer(path: string, method = 'GET'): Promise<Response> {
	const res = await fetch(`${plexURL}${path}`, {
		method,
		headers: { Accept: 'application/json', 'X-Plex-Token': ownerToken }
	});
	if (!res.ok) throw new Error(`test server: ${method} ${path.split('?')[0]}: HTTP ${res.status}`);
	return res;
}

type Metadata = { ratingKey: string; title: string };

/** The test server's collections whose titles start with the run's prefix. */
async function journeyCollections(): Promise<(Metadata & { items: string[] })[]> {
	const sections = (await (await plexServer('/library/sections')).json()) as {
		MediaContainer: { Directory?: { key: string; type: string }[] };
	};
	const out: (Metadata & { items: string[] })[] = [];
	for (const s of sections.MediaContainer.Directory ?? []) {
		if (s.type !== 'movie') continue;
		const list = (await (await plexServer(`/library/sections/${s.key}/collections`)).json()) as {
			MediaContainer: { Metadata?: Metadata[] };
		};
		for (const c of list.MediaContainer.Metadata ?? []) {
			if (!c.title.startsWith(runPrefix)) continue;
			const children = (await (
				await plexServer(`/library/collections/${c.ratingKey}/children`)
			).json()) as { MediaContainer: { Metadata?: Metadata[] } };
			out.push({ ...c, items: (children.MediaContainer.Metadata ?? []).map((m) => m.title) });
		}
	}
	return out;
}

/** Signs in from the page's Sign in with Plex button, approving on app.plex.tv as the owner. */
async function signInAsOwner(page: Page) {
	const popup = page.waitForEvent('popup');
	await page.getByRole('button', { name: 'Sign in with Plex' }).click();
	const authURL = await page
		.getByRole('link', { name: 'Open Plex to approve' })
		.getAttribute('href', { timeout: 30_000 });
	expect(authURL).toMatch(/^https:\/\/app\.plex\.tv\/auth#\?/);
	await approveOnPlex(await popup, authURL!);
}

test.beforeAll(() => {
	expect(ownerToken, 'PLEX_TEST_OWNER_TOKEN is set').not.toBe('');
});

// Whatever happens, the run leaves nothing behind in Plex.
test.afterAll(async () => {
	for (const c of await journeyCollections()) {
		await plexServer(`/library/collections/${c.ratingKey}`, 'DELETE');
	}
});

test('the owner signs in, syncs and categorizes the real server, and adds a collection to Plex', async ({
	page
}) => {
	// Reaching the server tries its unreachable Railway-internal address
	// before the public one, and a real sync and scan take a while.
	test.setTimeout(8 * 60_000);

	// Setup link, then the PIN approved as the test owner.
	await page.goto(setupLink(plexRealServerLog));
	await expect(page.getByRole('heading', { name: 'Set up Mithrandir' })).toBeVisible();
	await signInAsOwner(page);
	await expect(page.getByRole('heading', { name: /^Welcome, / })).toBeVisible({ timeout: 60_000 });

	// The model first, so the server's first sync goes on to auto-categorize.
	await page.goto('/settings/models');
	await page.getByRole('button', { name: 'Add provider' }).click();
	const form = page.getByRole('dialog', { name: 'Add provider' });
	await form.getByLabel('Provider').selectOption({ label: 'Ollama' });
	await form.getByLabel('Name').fill('fakellm');
	await form.getByLabel('Base URL').fill(fakellmURL);
	await form.getByRole('button', { name: 'Save provider' }).click();
	await expect(form).toBeHidden();
	const job = page.getByRole('form', { name: 'Auto-categorize job' });
	await job
		.getByRole('combobox', { name: 'Provider', exact: true })
		.selectOption({ label: 'fakellm' });
	await job.getByRole('combobox', { name: 'Model', exact: true }).selectOption('fake-chat');
	await expect(job.getByText('✓ Saved. Auto-categorize now uses fake-chat.')).toBeVisible();

	// Connect the test server, which plex.tv lists for the owner.
	await page.goto('/welcome');
	const server = page
		.getByRole('region', { name: 'Connect your Plex server' })
		.getByRole('listitem', { name: serverName });
	await expect(server).toContainText('Owner', { timeout: 60_000 });
	await server.getByRole('button', { name: 'Connect', exact: true }).click();
	await expect(page.getByRole('region', { name: 'Pick the libraries to organise' })).toContainText(
		'Organising Films',
		{ timeout: 3 * 60_000 }
	);

	// The sync queued auto-categorize, which fakellm answers with the Keaton
	// films (testdata/fakellm/plex-real-categorize.json).
	await page.goto('/review');
	const queue = page.getByRole('list', { name: 'Proposals' }).getByRole('listitem');
	// The queue reloads itself when the run finishes.
	await expect(queue.getByRole('link', { name: 'Buster Keaton Comedies' })).toBeVisible({
		timeout: 3 * 60_000
	});
	await queue.getByRole('link', { name: 'Buster Keaton Comedies' }).click();

	// Name it for this run, then add it to Plex.
	const title = page.getByRole('textbox', { name: 'Title' });
	await expect(title).toHaveValue('Buster Keaton Comedies');
	const titles = page.getByRole('list', { name: 'Titles' }).getByRole('listitem');
	await expect(titles).toHaveCount(3);
	const films = await titles.evaluateAll((items) => items.map((i) => i.getAttribute('aria-label')));
	await title.fill(collectionTitle);
	await title.press('Enter');
	await expect(queue.getByRole('link', { name: collectionTitle })).toBeVisible();
	await page.getByRole('button', { name: 'Add to Plex' }).click();
	await page
		.getByRole('dialog', { name: 'Add to Plex?' })
		.getByRole('button', { name: 'Add it' })
		.click();
	await expect(page.getByText('This collection is in Plex.')).toBeVisible({ timeout: 60_000 });

	// The real server holds it, with the three films.
	const inPlex = await journeyCollections();
	expect(inPlex.map((c) => c.title)).toEqual([collectionTitle]);
	expect([...inPlex[0].items].sort()).toEqual([...films].sort());
});
