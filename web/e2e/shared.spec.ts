import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import { sharedServers, url } from '../playwright.config';
import {
	fitsTheScreen,
	friendServerToken,
	ownerServerToken,
	plexCollections,
	plexPlaylists,
	signInWithPlex
} from './demo';

// A shared user's whole playlist journey, from chat to their own Plex
// playlist and back out, on a fresh demo server. It runs in the chromium
// project and again in the phone project at 390px, each against its own
// server: the owner sets up and invites on a desktop, and the friend does
// everything else at the project's size. Collections stay the owner's.

const server = (project: string) => sharedServers[project];

// eslint-disable-next-line no-empty-pattern -- Playwright needs the object pattern
test.use({ baseURL: async ({}, use, info) => use(url(server(info.project.name).port)) });

/** The places: the top bar on a desktop, the tab bar on a phone. */
const places = (page: Page, isMobile: boolean) =>
	page.getByRole('navigation', { name: isMobile ? 'Tabs' : 'Main' });

test('a shared user drafts a playlist in chat, adds it to their Plex, edits and deletes it, cannot touch collections, and disconnects the server', async ({
	page,
	browser,
	baseURL,
	isMobile,
	request
}, info) => {
	// Two people, a chat and three Plex writes take longer than one page's test.
	test.slow();
	const log = server(info.project.name).log;

	// The owner signs in on a desktop, connects the server, adds one of
	// auto-categorize's collections to Plex and invites a friend.
	const ownerContext = await browser.newContext({ baseURL });
	const owner = await ownerContext.newPage();
	await owner.goto('/');
	await signInWithPlex(owner, 'Demo Owner');
	await expect(owner.getByRole('heading', { name: 'Welcome, Demo Owner' })).toBeVisible();
	await owner
		.getByRole('region', { name: 'Connect your Plex server' })
		.getByRole('listitem', { name: 'Demo Plex Server' })
		.getByRole('button', { name: 'Connect', exact: true })
		.click();
	await owner
		.getByRole('region', { name: 'Connect your Plex server' })
		.getByRole('button', { name: 'Continue', exact: true })
		.click();
	const pick = owner.getByRole('region', { name: 'Pick the libraries to organize' });
	await pick.getByRole('switch', { name: 'Organize Movies' }).click();
	await pick.getByRole('button', { name: 'Continue with 1 library' }).click();
	await expect(owner.getByText('4 of 4 steps done')).toBeVisible();
	await owner.goto('/');
	const moviesRow = owner.getByRole('article', { name: 'Movies' });
	await moviesRow.getByRole('button', { name: 'More for Movies' }).click();
	await moviesRow.getByRole('button', { name: 'Auto-categorize' }).click();
	await owner.goto('/review');
	const potter = owner.getByRole('link', { name: 'Harry Potter' });
	await expect(potter).toBeVisible();
	const ownersProposal = (await potter.getAttribute('href')) ?? '';
	expect(ownersProposal).toMatch(/^\/review\/.+/);
	await owner.getByRole('link', { name: 'The Lord of the Rings' }).click();
	await owner.getByRole('button', { name: 'Add to Plex' }).click();
	await owner
		.getByRole('dialog', { name: 'Add to Plex?' })
		.getByRole('button', { name: 'Add it' })
		.click();
	await expect(owner.getByText('This collection is in Plex.')).toBeVisible();
	const plexLink =
		(await owner.getByRole('link', { name: 'Open in Plex' }).getAttribute('href')) ?? '';
	const collectionKey = decodeURIComponent(plexLink).match(/\/library\/metadata\/(\d+)$/)?.[1];
	expect(collectionKey).toBeTruthy();
	await owner.goto('/settings/people');
	await owner.getByRole('button', { name: 'Create invitation link' }).click();
	const invitation = (await owner.getByTestId('invitation-link').textContent()) ?? '';
	expect(invitation).toContain('/invite#');
	await ownerContext.close();

	// The friend accepts, connects the shared server and syncs the library.
	await page.goto(invitation);
	await expect(page.getByRole('heading', { name: 'Accept your invitation' })).toBeVisible();
	await signInWithPlex(page, 'Demo Friend');
	await expect(page).not.toHaveURL(/\/invite/);
	await page.goto('/settings/servers');
	const shared = page.getByRole('listitem', { name: 'Demo Plex Server' });
	await expect(shared).toContainText('Shared with you');
	await shared.getByRole('button', { name: 'Connect', exact: true }).click();
	// Home sends a user with no server to setup, so wait for the connection.
	await expect(shared).toContainText('Connected');
	await places(page, isMobile).getByRole('link', { name: 'Home' }).click();
	await expect(page.getByRole('article', { name: 'Movies' })).toContainText('38 movies');
	await fitsTheScreen(page);

	// The friend's own requests, as the browser would send them.
	const session = await (await page.request.get('/api/v1/auth/session')).json();
	const headers = { Origin: baseURL ?? '', 'X-CSRF-Token': session.csrfToken as string };

	// No collection proposals: the friend's queue is empty and the owner's
	// proposal is not found, nor can the friend add it to Plex.
	await places(page, isMobile)
		.getByRole('link', { name: /^Review/ })
		.click();
	await expect(page.getByRole('button', { name: 'Waiting 0' })).toBeVisible();
	await expect(page.getByText(/Nothing is waiting/)).toBeVisible();
	await page.goto(ownersProposal);
	await expect(page.getByRole('alert')).toBeVisible();
	await expect(page.getByRole('heading', { name: 'Harry Potter' })).toHaveCount(0);
	const apply = await page.request.post(
		`/api/v1${ownersProposal.replace('/review/', '/proposals/')}/apply`,
		{
			headers
		}
	);
	expect(apply.status()).toBe(404);

	// Chat drafts a playlist, and Add to Plex makes it in the friend's own
	// Plex account, not the owner's.
	await places(page, isMobile).getByRole('link', { name: 'Chat' }).click();
	const welcome = page.getByRole('heading', { name: 'What would you like to watch?' });
	await expect(welcome).toBeInViewport();
	await fitsTheScreen(page);
	const idea = page.getByRole('button', { name: 'A thriller for tonight' });
	await expect(idea).toBeInViewport();
	await idea.click();
	await expect(page.getByRole('textbox', { name: 'Message' })).toHaveValue(
		'A thriller for tonight'
	);
	await page.getByRole('textbox', { name: 'Message' }).fill('Make me a playlist for movie night');
	await expect(welcome).toBeVisible();
	await page.getByRole('button', { name: 'Send' }).click();
	await expect(welcome).toHaveCount(0);
	// The turn takes four model calls; wait for each thing it shows in turn,
	// as the Christmas chat does, rather than for the finished draft at once.
	const answer = page
		.getByRole('list', { name: 'Messages' })
		.getByRole('listitem', { name: 'Mithrandir' });
	// The reply appears only once the first model call ends, which a busy
	// CI runner can hold past the default 5s.
	await expect(answer).toContainText(
		'Looked through Movies for movies from Marvel Studios · 3 movies',
		{ timeout: 15_000 }
	);
	await expect(answer).toContainText('I drafted Movie Night with three Marvel movies.');
	const draft = answer.getByRole('article', { name: 'Draft: Movie Night' });
	await expect(draft.getByRole('list', { name: 'Items' }).getByRole('listitem')).toHaveCount(3);
	await fitsTheScreen(page);
	await draft.getByRole('button', { name: 'Send to review' }).click();
	await draft.getByRole('link', { name: 'Open in Review' }).click();
	await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Movie Night');
	await page.getByRole('button', { name: 'Add to Plex' }).click();
	const confirm = page.getByRole('dialog', { name: 'Add to Plex?' });
	await expect(confirm).toContainText('your playlist “Movie Night” with 3 movies');
	await confirm.getByRole('button', { name: 'Add it' }).click();
	await expect(page.getByText('This playlist is in Plex.')).toBeVisible();
	await fitsTheScreen(page);
	const theirs = await plexPlaylists(request, log, friendServerToken);
	expect(theirs.map((p) => [p.title, p.items.length])).toEqual([['Movie Night', 3]]);
	const owners = await plexPlaylists(request, log, ownerServerToken);
	expect(owners.map((p) => p.title)).not.toContain('Movie Night');

	// Their collections and playlists list the playlist and nothing of the
	// owner's: no collection, and no collection to adopt, which the server
	// refuses too.
	await places(page, isMobile).getByRole('link', { name: 'Collections' }).click();
	await expect(page).toHaveURL(/\/collections$/);
	const outputs = page.getByRole('list', { name: 'Collections and playlists' });
	await expect(outputs.getByRole('listitem')).toHaveCount(1);
	await expect(outputs.getByRole('link', { name: 'Movie Night' })).toHaveAccessibleDescription(
		/^Playlist · 3 movies/
	);
	await expect(page.getByRole('button', { name: 'Adopt The Lord of the Rings' })).toHaveCount(0);
	await fitsTheScreen(page);
	const { libraries } = (await (await page.request.get('/api/v1/libraries')).json()) as {
		libraries: { id: string; title: string }[];
	};
	const movies = libraries.find((l) => l.title === 'Movies')?.id;
	const adopt = await page.request.post(`/api/v1/libraries/${movies}/outputs`, {
		headers,
		data: { kind: 'collection', ratingKey: collectionKey }
	});
	expect(adopt.status()).toBe(409);

	// Edit the playlist: drop one film and save it to Plex.
	await outputs.getByRole('link', { name: 'Movie Night' }).click();
	await expect(page.getByRole('heading', { name: 'Movie Night' })).toBeVisible();
	await fitsTheScreen(page);
	await page.getByRole('button', { name: 'Add or remove movies' }).click();
	const remove = page.getByRole('button', { name: /^Remove / }).first();
	const dropped = ((await remove.getAttribute('aria-label')) ?? '').replace(/^Remove /, '');
	expect(dropped).not.toBe('');
	await remove.click();
	await expect(page.getByText('2 movies', { exact: true })).toBeVisible();
	await page.getByRole('button', { name: 'Save to Plex' }).click();
	await expect(page.getByText('Saved to Plex.')).toBeVisible();
	await expect(page.getByRole('list', { name: 'Titles' }).getByRole('listitem')).toHaveCount(2);
	const edited = await plexPlaylists(request, log, friendServerToken);
	expect(edited.map((p) => [p.title, p.items.length])).toEqual([['Movie Night', 2]]);
	expect(edited[0].items).not.toContain(dropped);

	// Delete it: it goes from Plex and from the list.
	await page.getByRole('button', { name: 'More actions' }).click();
	await page
		.getByRole('group', { name: 'More actions' })
		.getByRole('button', { name: 'Delete playlist' })
		.click();
	await page
		.getByRole('dialog', { name: 'Delete “Movie Night” from Plex?' })
		.getByRole('button', { name: 'Delete', exact: true })
		.click();
	await expect(page).toHaveURL(/\/collections$/);
	await expect(page.getByText('Nothing in Plex yet')).toBeVisible();
	await fitsTheScreen(page);
	expect(await plexPlaylists(request, log, friendServerToken)).toEqual([]);

	// Disconnect the server: one confirmation names what goes and what
	// stays, and the friend's libraries go while the owner's collection
	// stays in Plex. The server is offered to connect again, not connected.
	const collectionsBefore = await plexCollections(request, log);
	await page.goto('/settings/servers');
	await shared.getByRole('button', { name: 'Disconnect' }).click();
	const disconnect = page.getByRole('dialog', { name: 'Disconnect “Demo Plex Server”?' });
	await expect(disconnect).toContainText('Its libraries, movies and shows in Mithrandir');
	await expect(disconnect).toContainText('Nothing changes in Plex');
	await fitsTheScreen(page);
	await disconnect.getByRole('button', { name: 'Disconnect and delete' }).click();
	await expect(page.getByText('Disconnected “Demo Plex Server”.')).toBeVisible();
	await expect(shared.getByRole('button', { name: 'Connect', exact: true })).toBeVisible();
	await expect(shared).not.toContainText('Connected');
	const after = (await (await page.request.get('/api/v1/libraries')).json()) as {
		libraries: unknown[];
	};
	expect(after.libraries).toEqual([]);
	expect(await plexCollections(request, log)).toEqual(collectionsBefore);
	expect(collectionsBefore.map((c) => c.title)).toContain('The Lord of the Rings');
});
