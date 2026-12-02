import { expect, test, type Page } from '@playwright/test';
import { fakellmURL, plexRealServerLog } from '../playwright.config';
import { setupLink } from './demo';

// The owner's journey against the real Plex test server on Railway
// (docs/specs/real-plex-test-env.md, "Browser journey"): the built binary,
// not in demo mode, with fakellm as its model. The owner signs in through the
// setup link, connects the test server, which syncs, runs auto-categorize,
// adds the Keaton collection to Plex, and Plex holds it. Only plex-real.yml
// runs it (`make e2e-plex-real`), nightly and on demand.
//
// The owner's plex.tv token comes from the environment. It goes only to
// plex.tv and the test server from this process: never into the page, a log
// line or an error message.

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

const plexTV = 'https://plex.tv';
// Who approves the PIN, to plex.tv. plex.tv links a PIN only for Plex Web: as
// its own product it answered 403 "This action is not available for this
// device", and a signed-in app.plex.tv page in Playwright never rendered
// (2026-11-28, docs/specs/real-plex-test-env.md). Mike chose to present as
// Plex Web, for the throwaway test owner only. The identifier is fixed so
// nightly runs reuse one device in that account instead of adding one each.
const plexWebClient = {
	'X-Plex-Client-Identifier': 'mithrandir-plex-real-journey',
	'X-Plex-Product': 'Plex Web',
	'X-Plex-Version': '4.145.0',
	'X-Plex-Platform': 'Chrome',
	'X-Plex-Platform-Version': '130.0',
	'X-Plex-Device': 'Linux',
	'X-Plex-Device-Name': 'Mithrandir real-Plex journey',
	'X-Plex-Model': 'hosted'
};

/** plex.tv's error messages from a refused call, without anything else it said. */
async function plexErrors(res: Response): Promise<string> {
	try {
		const body = (await res.json()) as { errors?: { message?: string }[] };
		return (body.errors ?? []).map((e) => e.message ?? '').join('; ');
	} catch {
		return '';
	}
}

/**
 * Approves the PIN in an app.plex.tv/auth URL as the owner, through plex.tv's
 * API with the owner's token, as a signed-in browser does when its person
 * accepts (the spec's first way): `PUT /api/v2/pins/link` with the PIN's
 * code. No password and no Plex web page.
 */
async function approvePin(authURL: string) {
	const code = new URLSearchParams(new URL(authURL).hash.replace(/^#\??/, '')).get('code');
	expect(code, 'the auth URL carries the PIN code').toBeTruthy();
	const res = await fetch(`${plexTV}/api/v2/pins/link`, {
		method: 'PUT',
		headers: { Accept: 'application/json', 'X-Plex-Token': ownerToken, ...plexWebClient },
		body: new URLSearchParams({ code: code! })
	});
	if (!res.ok) {
		throw new Error(`plex.tv refused to link the PIN: HTTP ${res.status} ${await plexErrors(res)}`);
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

/** Signs in from the page's Sign in with Plex button, approving the PIN through plex.tv. */
async function signInAsOwner(page: Page) {
	const popup = page.waitForEvent('popup');
	await page.getByRole('button', { name: 'Sign in with Plex' }).click();
	// The waiting card links the same URL the popup opens. The popup is not
	// needed, so it closes before Plex's web app loads in it.
	const authURL = await page
		.getByRole('link', { name: 'Open Plex to approve' })
		.getAttribute('href', { timeout: 30_000 });
	expect(authURL).toMatch(/^https:\/\/app\.plex\.tv\/auth#\?/);
	await (await popup).close();
	await approvePin(authURL!);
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

// DEBUG (temporary): print the page when the journey fails.
test.afterEach(async ({ page }, info) => {
	if (info.status === info.expectedStatus) return;
	console.log('DEBUG URL', page.url());
	console.log('DEBUG PAGE\n' + (await page.locator('body').ariaSnapshot()));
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

	// The models first, so the owner can auto-categorize once the server
	// synced. Home sends an admin to setup until every job has a model, and
	// this build has no built-in embedder, so fakellm serves every job.
	await page.goto('/settings/models');
	await page.getByRole('button', { name: 'Add provider' }).click();
	const form = page.getByRole('dialog', { name: 'Add provider' });
	await form.getByLabel('Provider').selectOption({ label: 'Ollama' });
	await form.getByLabel('Name').fill('fakellm');
	await form.getByLabel('Base URL').fill(fakellmURL);
	await form.getByRole('button', { name: 'Save provider' }).click();
	await expect(form).toBeHidden();
	for (const [name, model] of [
		['Chat', 'fake-chat'],
		['Auto-categorize', 'fake-chat'],
		['Search index', 'fake-embed']
	]) {
		const job = page.getByRole('form', { name: `${name} job` });
		await job
			.getByRole('combobox', { name: 'Provider', exact: true })
			.selectOption({ label: 'fakellm' });
		await job.getByRole('combobox', { name: 'Model', exact: true }).selectOption(model);
		await expect(job.getByText(`✓ Saved. ${name} now uses ${model}.`)).toBeVisible();
	}

	// Connect the test server, which plex.tv lists for the owner.
	await page.goto('/welcome');
	const server = page
		.getByRole('region', { name: 'Connect your Plex server' })
		.getByRole('listitem', { name: serverName });
	await expect(server).toContainText('Owner', { timeout: 60_000 });
	await server.getByRole('button', { name: 'Connect', exact: true }).click();
	await page
		.getByRole('region', { name: 'Connect your Plex server' })
		.getByRole('button', { name: 'Continue', exact: true })
		.click();
	// The first sync lists the libraries off; organise Films.
	const pick = page.getByRole('region', { name: 'Pick the libraries to organise' });
	await pick.getByRole('switch', { name: 'Organise Films' }).click({ timeout: 3 * 60_000 });
	await pick.getByRole('button', { name: 'Continue with 1 library' }).click();
	await expect(pick).toContainText('Organising Films', { timeout: 3 * 60_000 });

	// Nothing categorizes on its own: once Films synced and indexed, the owner
	// runs auto-categorize from its card on Home, which fakellm answers with
	// the Keaton films (testdata/fakellm/plex-real-categorize.json).
	await page.goto('/');
	await expect(page).toHaveURL(/\/$/);
	const filmsCard = page.getByRole('article', { name: 'Films' });
	await expect(filmsCard.getByText('Not auto-categorized yet')).toBeVisible({ timeout: 60_000 });
	await expect(filmsCard).not.toContainText('Never', { timeout: 3 * 60_000 });
	await expect(filmsCard.getByRole('status')).toHaveCount(0, { timeout: 3 * 60_000 });
	await filmsCard.getByRole('button', { name: 'Auto-categorize' }).click();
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
