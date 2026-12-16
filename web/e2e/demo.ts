import { readFileSync } from 'node:fs';
import { expect, type APIRequestContext, type Page } from '@playwright/test';

// Helpers shared by the end-to-end tests: what a demo server logged at
// startup, its fake Plex, and signing in through fake Plex's page. `log` is
// the server's log file from playwright.config.ts.

/** The first value of `key` the server logged at startup. */
function logged(log: string, key: string): string {
	for (const line of readFileSync(log, 'utf8').split('\n')) {
		if (!line.includes(key)) continue;
		return (JSON.parse(line) as Record<string, string>)[key];
	}
	throw new Error(`no ${key} in ${log}`);
}

/** The demo's fake Plex URL, which serves plex.tv and the server. */
export const plexURL = (log: string) => logged(log, 'plex_url');

/** The demo owner's server token on fake Plex. */
export const ownerServerToken = 'fake-server-token';
/** The demo friend's server token on fake Plex, for their own playlists. */
export const friendServerToken = 'fake-friend-server-token';

/** Reads the demo's fake Plex server API directly, as the server owner unless another token is given. */
async function plexGet<T>(
	request: APIRequestContext,
	log: string,
	path: string,
	token = ownerServerToken
): Promise<T> {
	const res = await request.get(`${plexURL(log)}${path}`, {
		headers: { Accept: 'application/json', 'X-Plex-Token': token }
	});
	expect(res.ok()).toBe(true);
	return ((await res.json()) as { MediaContainer: T }).MediaContainer;
}

/**
 * Makes something in the demo's fake Plex directly, as a person would in
 * Plex itself: a collection as the owner, or a playlist as whoever's token
 * is given. The query names what to make and its films.
 */
export async function plexPost(
	request: APIRequestContext,
	log: string,
	path: string,
	token = ownerServerToken
) {
	const res = await request.post(`${plexURL(log)}${path}`, {
		headers: { Accept: 'application/json', 'X-Plex-Token': token }
	});
	expect(res.ok()).toBe(true);
}

/** The demo server's films as a Plex item URI, for making a collection or playlist. */
export const plexItems = (...ratingKeys: string[]) =>
	encodeURIComponent(
		`server://fake-pms-0001/com.plexapp.plugins.library/library/metadata/${ratingKeys.join(',')}`
	);

/**
 * Each collection in one of the demo's sections, the movie section unless
 * another is given, with its titles, as Plex holds them.
 */
export async function plexCollections(request: APIRequestContext, log: string, section = '1') {
	const { Metadata } = await plexGet<{ Metadata: { ratingKey: string; title: string }[] }>(
		request,
		log,
		`/library/sections/${section}/collections`
	);
	return Promise.all(
		Metadata.map(async (c) => {
			const children = await plexGet<{ Metadata: { title: string }[] }>(
				request,
				log,
				`/library/collections/${c.ratingKey}/children`
			);
			return { title: c.title, items: children.Metadata.map((m) => m.title) };
		})
	);
}

/** Each of an account's own playlists with its titles, as Plex holds them. */
export async function plexPlaylists(request: APIRequestContext, log: string, token: string) {
	type Items = { Metadata?: { ratingKey: string; title: string }[] };
	const { Metadata = [] } = await plexGet<Items>(
		request,
		log,
		'/playlists?playlistType=video',
		token
	);
	return Promise.all(
		Metadata.map(async (p) => {
			const entries = await plexGet<Items>(request, log, `/playlists/${p.ratingKey}/items`, token);
			return { title: p.title, items: (entries.Metadata ?? []).map((m) => m.title) };
		})
	);
}

/** Clicks Sign in with Plex and approves as account on fake Plex's page. */
export async function signInWithPlex(page: Page, account: string) {
	const opened = page.waitForEvent('popup');
	await page.getByRole('button', { name: 'Sign in with Plex' }).click();
	const popup = await opened;
	await popup.getByRole('button', { name: account }).click();
	// The page closes the popup once its poll sees the approval, or refuses
	// the sign-in. It polls every two seconds, so wait for that here: the
	// caller's next check then has its whole timeout for the page itself.
	if (!popup.isClosed()) await popup.waitForEvent('close', { timeout: 15_000 });
}

/**
 * The page fits the screen: nothing scrolls sideways. A phone zooms out to fit
 * a page that is too wide, which widens innerWidth with it, so this compares
 * against the layout viewport's width instead.
 */
export async function fitsTheScreen(page: Page) {
	await expect
		.poll(() =>
			page.evaluate(() => {
				const root = document.documentElement;
				return root.scrollWidth - root.clientWidth;
			})
		)
		.toBeLessThanOrEqual(0);
}
