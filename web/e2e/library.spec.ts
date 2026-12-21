import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import { serverLog } from '../playwright.config';
import {
	friendServerToken,
	ownerServerToken,
	plexCollections as collectionsIn,
	plexPlaylists,
	signInWithPlex
} from './demo';

// Sign-in, sync, categorization, review, apply and chat in a real browser: the
// built binary in demo mode with its in-process fake Plex and fake model.
// Nothing is mocked or intercepted. The tests share
// one server, whose first sign-in sets it up, so they run in order.
test.describe.configure({ mode: 'serial' });

const plexCollections = (request: Parameters<typeof collectionsIn>[0]) =>
	collectionsIn(request, serverLog);

/** The top bar's links to the main places. */
const mainNav = (page: Page) => page.getByRole('navigation', { name: 'Main' });

test('the owner sets Mithrandir up, is guided through connecting, picking libraries and a first look, and finds a movie', async ({
	page
}) => {
	await page.goto('/');
	await expect(page.getByRole('heading', { name: 'Set up Mithrandir' })).toBeVisible();
	await signInWithPlex(page, 'Demo Owner');
	await expect(page.getByTestId('signed-in-user')).toHaveText('Demo Owner');

	// The first sign-in lands on setup, which walks through connecting a
	// server, picking its libraries and following the first look at them.
	// Demo mode comes with its models set.
	await expect(page.getByRole('heading', { name: 'Welcome, Demo Owner' })).toBeVisible();
	const server = page
		.getByRole('region', { name: 'Connect your Plex server' })
		.getByRole('listitem', { name: 'Demo Plex Server' });
	await expect(server).toContainText('Owner');
	await server.getByRole('button', { name: 'Connect' }).click();
	await page
		.getByRole('region', { name: 'Connect your Plex server' })
		.getByRole('button', { name: 'Continue', exact: true })
		.click();

	// The server's first sync lists its two movie libraries, both off, and
	// the step waits for the owner to pick: they organise Movies only.
	const pick = page.getByRole('region', { name: 'Pick the libraries to organize' });
	const shorts = pick.getByRole('switch', { name: 'Organize Shorts' });
	await expect(shorts).toHaveAttribute('aria-checked', 'false');
	await expect(page.getByText('2 of 4 steps done')).toBeVisible();
	await pick.getByRole('switch', { name: 'Organize Movies' }).click();
	await pick.getByRole('button', { name: 'Continue with 1 library' }).click();
	await expect(pick).toContainText('Organizing Movies.');

	// The last step follows the sync and the search index; setup is done when
	// both are. Nothing auto-categorizes on its own: it asks.
	const look = page.getByRole('region', { name: 'First look' });
	await expect(page.getByText('4 of 4 steps done')).toBeVisible();
	await expect(page.getByRole('heading', { name: "You're all set" })).toBeVisible();
	await expect(look).toContainText('38 movies in Movies.');
	// The Plex webhook is an optional last step: it stays closed and setup is
	// done without it.
	const hook = page.getByRole('region', { name: 'Get new movies and shows right away' });
	await expect(hook).toContainText('Optional');
	await expect(
		hook.getByRole('button', { name: /Get new movies and shows right away/ })
	).toHaveAttribute('aria-expanded', 'false');
	await page
		.getByRole('region', { name: 'Choose an AI model' })
		.getByRole('button', { name: 'Continue', exact: true })
		.click();
	// What was made in Plex comes before First look; skip it.
	await page
		.getByRole('region', { name: 'Your collections and playlists in Plex' })
		.getByRole('button', { name: 'Skip', exact: true })
		.click();
	await expect(look.getByRole('status', { name: 'Movies status' })).toHaveText(
		'38 movies · ready for chat'
	);
	// Suggestions are the owner's to ask for: the box starts unticked, and
	// there is no Not now.
	await expect(
		look.getByRole('checkbox', { name: 'Suggest collections for Movies' })
	).not.toBeChecked();
	await expect(look.getByRole('button', { name: 'Not now' })).toHaveCount(0);
	await expect(look.getByText('No suggestions for now.')).toBeVisible();
	await pick.getByRole('button', { name: /Pick the libraries/ }).click();
	await expect(pick.getByRole('switch', { name: 'Organize Movies' })).toHaveAttribute(
		'aria-checked',
		'true'
	);
	// Only the picked library synced: Shorts stays off and unread.
	await expect(shorts).toHaveAttribute('aria-checked', 'false');
	await expect(pick.getByRole('listitem', { name: 'Shorts' })).toContainText(
		'Demo Plex Server · off'
	);

	await page.getByRole('link', { name: /Browse your libraries/ }).click();
	const library = page
		.getByRole('region', { name: 'Demo Plex Server' })
		.getByRole('article', { name: 'Movies' });
	await expect(library).toContainText('38 movies');
	await expect(library).toContainText('not auto-categorized yet');

	// The library offers filters based on the films it holds.
	await library.getByRole('link', { name: 'Browse' }).click();
	await expect(page.getByText('38 movies · Demo Plex Server')).toBeVisible();
	const grid = page.getByRole('list', { name: 'Movies' }).getByRole('listitem');
	await expect(grid).toHaveCount(38);
	const filters = page.getByRole('navigation', { name: 'Filters' });
	await filters.getByRole('button', { name: 'Filters' }).click();
	await page.getByRole('combobox', { name: 'Decade' }).click();
	await page.getByRole('option', { name: '1940s' }).click();
	await page.getByRole('link', { name: 'Apply filters' }).click();
	await expect(filters.getByRole('link', { name: 'Remove 1940s' })).toHaveAttribute(
		'aria-current',
		'true'
	);
	await expect(grid).toHaveText([
		/It's a Wonderful Life.*1946 · Frank Capra/,
		/Miracle on 34th Street/
	]);
	await filters.getByRole('link', { name: 'Clear filters' }).click();
	await expect(grid).toHaveCount(38);

	await page.getByRole('searchbox', { name: 'Search titles' }).fill('romulus');
	await page.getByRole('button', { name: 'Search' }).click();
	await expect(grid).toHaveCount(1);
	await expect(page.getByRole('status', { name: 'Results' })).toHaveText(
		'1 movie matching “romulus”'
	);
	await grid.getByRole('link', { name: /Alien: Romulus/ }).click();
	const film = page.getByRole('article', { name: 'Alien: Romulus' });
	await expect(film).toContainText('2024');
	await expect(film).toContainText('Fede Álvarez');
});

test('the owner, set up without the webhook, connects it from setup and sees Plex connected', async ({
	page,
	request
}) => {
	// Setup is done without the optional webhook step, so signing in lands on Home.
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page).toHaveURL(/:\d+\/$/);

	await page.goto('/welcome');
	await expect(page.getByText('4 of 4 steps done')).toBeVisible();
	const hook = page.getByRole('region', { name: 'Get new movies and shows right away' });
	await hook.getByRole('button', { name: /Get new movies and shows right away/ }).click();
	// Opening the step made the URL; the check waits for Plex.
	const url = (await hook.getByTestId('webhook-url').textContent())?.trim() ?? '';
	expect(url).toMatch(/\/api\/v1\/webhooks\/plex\/.+/);
	const check = hook.getByRole('status', { name: 'Webhook check' });
	await expect(check).toContainText('Waiting for Plex…');

	// Plex posts any event, as it does when something plays.
	const res = await request.post(url, {
		multipart: { payload: JSON.stringify({ event: 'media.play' }) }
	});
	expect(res.ok()).toBe(true);

	await expect(check).toHaveText('Plex is connected.', { timeout: 15_000 });
	await hook.getByRole('button', { name: 'Done', exact: true }).click();
	await expect(page).toHaveURL(/:\d+\/$/);
});

test('categorization stages proposals; the owner edits one and adds it to Plex', async ({
	page,
	request
}) => {
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page).toHaveURL(/:\d+\/$/);

	// The owner runs auto-categorize from the library's card on Home, and the
	// demo model keeps two groups. The queue reloads when the run finishes.
	const moviesRow = page.getByRole('article', { name: 'Movies' });
	await moviesRow.getByRole('button', { name: 'More for Movies' }).click();
	await moviesRow.getByRole('button', { name: 'Auto-categorize' }).click();
	await mainNav(page)
		.getByRole('link', { name: /^Review/ })
		.click();
	const queue = page.getByRole('list', { name: 'Proposals' }).getByRole('listitem');
	await expect(queue).toHaveCount(2);
	await expect(page.getByRole('button', { name: 'Waiting 2' })).toBeVisible();
	await queue.getByRole('link', { name: 'The Lord of the Rings' }).click();

	// The proposal opens beside the queue and says why it was suggested.
	const title = page.getByRole('textbox', { name: 'Title' });
	await expect(title).toHaveValue('The Lord of the Rings');
	await expect(
		page.getByText(/New collection · series · suggested by auto-categorize/)
	).toBeVisible();
	await expect(page.getByRole('region', { name: 'Why Mithrandir suggested this' })).toContainText(
		'Auto-categorize found 3 movies that belong together.'
	);
	await expect(page.getByText('Nothing changes in Plex until you add it.')).toBeVisible();

	// Edit in place: rename it and drop one film; the queue follows.
	const titles = page.getByRole('list', { name: 'Titles' }).getByRole('listitem');
	await expect(titles).toHaveCount(3);
	await title.fill('Middle-earth');
	await title.press('Enter');
	await expect(queue.getByRole('link', { name: 'Middle-earth' })).toBeVisible();
	await page.getByRole('button', { name: 'Remove The Lord of the Rings: The Two Towers' }).click();
	await expect(titles).toHaveCount(2);
	await expect(page.getByRole('heading', { name: '2 movies' })).toBeVisible();

	// Add to Plex approves and applies in one step, after one confirmation.
	await page.getByRole('button', { name: 'Add to Plex' }).click();
	await page
		.getByRole('dialog', { name: 'Add to Plex?' })
		.getByRole('button', { name: 'Add it' })
		.click();
	await expect(page.getByText('This collection is in Plex.')).toBeVisible();
	await expect(page.getByRole('link', { name: 'Open in Plex' })).toBeVisible();

	// Fake Plex holds exactly that one collection, with the edited title and
	// the two films left.
	expect(await plexCollections(request)).toEqual([
		{
			title: 'Middle-earth',
			items: [
				'The Lord of the Rings: The Fellowship of the Ring',
				'The Lord of the Rings: The Return of the King'
			]
		}
	]);

	// The other proposal is still waiting; the added one is under In Plex.
	await expect(page.getByRole('button', { name: 'Waiting 1' })).toBeVisible();
	await expect(queue).toHaveCount(1);
	await expect(queue).toContainText('Harry Potter');
	await page.getByRole('button', { name: 'In Plex 1' }).click();
	await expect(queue).toHaveCount(1);
	await expect(queue).toContainText('Middle-earth');

	// The Collections tab shows it as a card, with its films; no sync has
	// compared it with Plex yet. With one library there is no library picker.
	await mainNav(page).getByRole('link', { name: 'Collections' }).click();
	await expect(page).toHaveURL(/\/collections$/);
	await expect(page.getByRole('heading', { name: 'Collections', exact: true })).toBeVisible();
	await expect(page.getByRole('combobox', { name: 'Library' })).toHaveCount(0);
	const outputs = page.getByRole('list', { name: 'Collections and playlists' });
	await expect(outputs.getByRole('link', { name: 'Middle-earth' })).toHaveAccessibleDescription(
		'Collection · 2 movies'
	);
	// The counts include the collection here and the playlist waiting for adoption.
	const kind = page.getByRole('group', { name: 'Kind' });
	await expect(kind.getByRole('button', { name: 'All 2' })).toBeVisible();
	await expect(kind.getByRole('button', { name: 'Collections 1' })).toBeVisible();
	await expect(kind.getByRole('button', { name: 'Playlists 1' })).toBeVisible();
	await expect(outputs.getByRole('link')).toHaveCount(1);

	// A playlist the owner made in Plex can be adopted without changing Plex.
	const madeInPlex = page.getByRole('list', { name: 'Made in Plex' });
	await madeInPlex.getByRole('button', { name: 'Adopt Alien Night' }).click();
	await expect(outputs.getByRole('link', { name: 'Alien Night' })).toHaveAccessibleDescription(
		'Playlist · 2 movies'
	);
	await expect(madeInPlex).toHaveCount(0);
	await kind.getByRole('button', { name: 'Playlists 1' }).click();
	await expect(outputs.getByRole('link')).toHaveCount(1);
	await kind.getByRole('button', { name: 'All 2' }).click();

	// Sort and view are independent. Both modes keep the current title order.
	const sort = page.getByRole('combobox', { name: 'Sort by' });
	await sort.click();
	await page.getByRole('option', { name: 'Title Z–A' }).click();
	const table = page.getByRole('table', { name: 'Collections and playlists' });
	await page.getByRole('button', { name: 'List view' }).click();
	await expect(sort).toHaveText('Title Z–A');
	await expect(table.getByRole('link').first()).toHaveAccessibleName('Middle-earth');
	await table.getByRole('button', { name: 'Title' }).click();
	await expect(sort).toHaveText('Title A–Z');
	await expect(table.getByRole('link').first()).toHaveAccessibleName('Alien Night');
	await page.getByRole('button', { name: 'Grid view' }).click();
	await expect(outputs.getByRole('link').first()).toHaveAccessibleName('Alien Night');
	await outputs.getByRole('link', { name: 'Middle-earth' }).click();
	await expect(page).toHaveURL(/\/collections\/[^/]+$/);
	await expect(page.getByRole('heading', { name: 'Middle-earth' })).toBeVisible();
	await expect(page.getByRole('list', { name: 'Titles' }).getByRole('listitem')).toHaveCount(2);
	await expect(page.getByText('Collection · Movies')).toBeVisible();
	await expect(page.getByText('not checked yet')).toBeVisible();
	await expect(page.getByRole('region', { name: 'Compared with Plex' })).toHaveCount(0);
	await expect(page.getByRole('link', { name: 'Open in Plex' })).toHaveAttribute(
		'href',
		/^https:\/\/app\.plex\.tv\//
	);
	await page.getByRole('link', { name: '← Collections' }).click();
	await expect(page).toHaveURL(/\/collections$/);

	// Browse media opens the library, where the films still waiting for
	// review carry a badge, and a film's page links to its proposal.
	await page.getByRole('button', { name: 'Browse media' }).click();
	await page.getByRole('list', { name: 'Libraries' }).getByRole('link', { name: 'Movies' }).click();
	await expect(page).toHaveURL(/\/libraries\/[^/]+$/);
	await page.getByRole('button', { name: 'Filters' }).click();
	await page.getByRole('combobox', { name: 'Genre' }).click();
	await page.getByRole('option', { name: 'Family' }).click();
	await page.getByRole('link', { name: 'Apply filters' }).click();
	await expect(page.getByRole('link', { name: 'Remove Family' })).toBeVisible();
	const waiting = page
		.getByRole('list', { name: 'Movies' })
		.getByRole('listitem')
		.filter({ hasText: 'In a proposal' });
	await expect(waiting).toHaveCount(8);
	await expect(waiting).toContainText(Array(8).fill(/Harry Potter/));
	await waiting.first().getByRole('link').click();
	const proposals = page.getByRole('list', { name: 'Proposals' });
	await expect(proposals).toContainText('Harry Potter');
	await expect(proposals).toContainText('Staged');
	await proposals.getByRole('link', { name: 'Harry Potter' }).click();
	await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Harry Potter');
});

test('a shared user joins through an invitation, sees no collection proposals and adds a playlist', async ({
	page,
	browser,
	request
}) => {
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page).toHaveURL(/:\d+\/$/);
	await mainNav(page).getByRole('link', { name: 'Review' }).click();
	const ownersProposal = page.getByRole('link', { name: 'Harry Potter' });
	await expect(ownersProposal).toBeVisible();
	const proposalPath = (await ownersProposal.getAttribute('href')) ?? '';
	expect(proposalPath).toMatch(/^\/review\/.+/);

	await mainNav(page).getByRole('link', { name: 'Settings' }).click();
	await page
		.getByRole('navigation', { name: 'Settings' })
		.getByRole('link', { name: 'People' })
		.click();
	await page.getByRole('button', { name: 'Create invitation link' }).click();
	const invitation = (await page.getByTestId('invitation-link').textContent()) ?? '';
	expect(invitation).toContain('/invite#');

	// The friend opens the link in their own browser.
	const friend = await (await browser.newContext()).newPage();
	await friend.goto(invitation);
	await expect(friend.getByRole('heading', { name: 'Accept your invitation' })).toBeVisible();
	await signInWithPlex(friend, 'Demo Friend');
	await expect(friend.getByTestId('signed-in-user')).toHaveText('Demo Friend');

	// Settings shows them only what they can use; they connect the shared
	// server there and sync the same library.
	await mainNav(friend).getByRole('link', { name: 'Settings' }).click();
	const settings = friend.getByRole('navigation', { name: 'Settings' });
	await expect(settings.getByRole('link', { name: 'People' })).toHaveCount(0);
	await expect(settings.getByRole('link', { name: 'Plex servers' })).toHaveAttribute(
		'aria-current',
		'page'
	);
	const server = friend.getByRole('listitem', { name: 'Demo Plex Server' });
	await expect(server).toContainText('Shared with you');
	await server.getByRole('button', { name: 'Connect' }).click();
	// Home sends a user with no server to setup, so wait for the connection.
	await expect(server).toContainText('Connected');
	await mainNav(friend).getByRole('link', { name: 'Home' }).click();
	await expect(friend.getByRole('article', { name: 'Movies' })).toContainText('38 movies');

	// Collections are the owner's: the friend's queue is empty, and the
	// owner's proposal is not found.
	await mainNav(friend).getByRole('link', { name: 'Review' }).click();
	await expect(friend.getByRole('button', { name: 'Waiting 0' })).toBeVisible();
	await expect(friend.getByText(/Nothing is waiting/)).toBeVisible();
	await friend.goto(proposalPath);
	await expect(friend.getByRole('heading', { name: 'Harry Potter' })).toHaveCount(0);
	await expect(friend.getByRole('alert')).toBeVisible();

	// Chat drafts a playlist for them, and Add to Plex makes it in their own
	// Plex account, not the owner's.
	await mainNav(friend).getByRole('link', { name: 'Chat' }).click();
	await expect(
		friend.getByRole('heading', { name: 'What would you like to watch?' })
	).toBeVisible();
	await friend.getByRole('textbox', { name: 'Message' }).fill('Make me a playlist for movie night');
	await friend.getByRole('button', { name: 'Send' }).click();
	// The turn takes four model calls; wait for each thing it shows in turn,
	// as the Christmas chat does, rather than for the finished draft at once.
	const answer = friend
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
	await draft.getByRole('button', { name: 'Send to review' }).click();
	await draft.getByRole('link', { name: 'Open in Review' }).click();
	await expect(friend.getByRole('textbox', { name: 'Title' })).toHaveValue('Movie Night');
	await friend.getByRole('button', { name: 'Add to Plex' }).click();
	const confirm = friend.getByRole('dialog', { name: 'Add to Plex?' });
	await expect(confirm).toContainText('your playlist “Movie Night” with 3 movies');
	await confirm.getByRole('button', { name: 'Add it' }).click();
	await expect(friend.getByText('This playlist is in Plex.')).toBeVisible();
	await expect(friend.getByRole('link', { name: 'Open in Plex' })).toHaveAttribute(
		'href',
		/^https:\/\/app\.plex\.tv\/desktop\/#!\/server\/.+\/playlist\?key=%2Fplaylists%2F\d+$/
	);
	const theirs = await plexPlaylists(request, serverLog, friendServerToken);
	expect(theirs.map((p) => [p.title, p.items.length])).toEqual([['Movie Night', 3]]);
	const owners = await plexPlaylists(request, serverLog, ownerServerToken);
	expect(owners.map((p) => p.title)).not.toContain('Movie Night');
	await friend.context().close();
});

test('the owner disables a shared user', async ({ page }) => {
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page).toHaveURL(/:\d+\/$/);
	await page.goto('/settings/people');
	const member = page.getByRole('listitem', { name: 'demo-friend' });
	await expect(member).toContainText('Member');
	await member.getByRole('button', { name: 'Disable' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Disable user' }).click();
	await expect(member).toContainText('Disabled');
});

test('settings lead with what each job uses, and the owner cannot disable themselves', async ({
	page
}) => {
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page).toHaveURL(/:\d+\/$/);
	await mainNav(page).getByRole('link', { name: 'Settings' }).click();
	const menu = page.getByRole('navigation', { name: 'Settings' });
	await expect(menu.getByRole('link')).toHaveText([
		'Plex servers',
		'Libraries',
		'AI models',
		'People',
		'Usage',
		'Monitoring',
		'Network',
		'Debug',
		'Agents',
		'About'
	]);

	// Libraries lists the server's libraries, each with a switch. Turning one
	// off keeps what it has; turning it on again syncs it.
	await menu.getByRole('link', { name: 'Libraries' }).click();
	const movies = page.getByRole('listitem', { name: 'Movies' });
	const organise = movies.getByRole('switch', { name: 'Organize Movies' });
	await expect(movies).toContainText('Demo Plex Server · 38 movies');
	await expect(organise).toHaveAttribute('aria-checked', 'true');
	await organise.click();
	await expect(organise).toHaveAttribute('aria-checked', 'false');
	await expect(movies).toContainText('Demo Plex Server · off');
	await organise.click();
	await expect(organise).toHaveAttribute('aria-checked', 'true');
	await expect(async () => {
		await page.reload();
		await expect(movies).toContainText('38 movies', { timeout: 1000 });
	}).toPass();

	// Demo mode picks its bundled model for every job and indexes the library.
	// Turning Movies on again re-indexes it, and the page shows the index as it
	// was when it loaded, so reload until the rebuild is done.
	await menu.getByRole('link', { name: 'AI models' }).click();
	await expect(page).toHaveURL(/\/settings\/models$/);
	await expect(async () => {
		await page.reload();
		await expect(page.getByRole('status', { name: 'Search index health' })).toHaveText(
			'38 of 38 titles indexed',
			{ timeout: 2000 }
		);
	}).toPass();
	// Chat lists the models people can pick: the demo offers its one.
	const chat = page.getByRole('region', { name: 'Chat job' });
	await expect(chat.getByRole('listitem')).toHaveCount(1);
	await expect(chat.getByRole('listitem', { name: 'demo-chat' })).toContainText('Default');
	await expect(page.getByRole('status', { name: 'Chat health', exact: true })).toHaveText(
		'Not checked yet'
	);
	await chat.getByRole('button', { name: 'Check' }).click();
	await expect(page.getByRole('status', { name: 'Chat health', exact: true })).toHaveText(
		'Working'
	);
	await expect(page.getByRole('listitem', { name: 'Demo model' })).toBeVisible();

	// Everyone else can be disabled or removed; the owner's own row has no such buttons.
	await menu.getByRole('link', { name: 'People' }).click();
	const self = page.getByRole('listitem', { name: 'demo-owner' });
	await expect(self).toContainText('You');
	await expect(self.getByRole('button')).toHaveCount(0);
});

test('the demo shows its model settings read-only', async ({ page }) => {
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page).toHaveURL(/:\d+\/$/);

	// Any visitor is the demo's admin, so its models stay on the bundled fake.
	await page.goto('/settings/models');
	await expect(page.getByText(/its model settings are fixed/)).toBeVisible();
	await expect(page.getByRole('button', { name: 'Add provider' })).toHaveCount(0);
	const demo = page.getByRole('listitem', { name: 'Demo model' });
	await expect(demo.getByRole('button', { name: 'Test' })).toBeVisible();
	await expect(demo.getByRole('button', { name: 'Edit' })).toHaveCount(0);
	await expect(demo.getByRole('button', { name: 'Delete' })).toHaveCount(0);
	const embed = page.getByRole('form', { name: 'Search index job' });
	await expect(embed.getByRole('combobox', { name: 'Provider' })).toBeDisabled();
	await expect(embed.getByRole('combobox', { name: 'Model' })).toBeDisabled();
	await expect(embed.getByRole('combobox', { name: 'Model' })).toHaveText('demo-embed');
	await expect(embed.getByRole('region', { name: 'Suggested cloud model' })).toHaveCount(0);
});

test('the owner asks chat for Christmas movies and stages the draft into the review queue', async ({
	page
}) => {
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page).toHaveURL(/:\d+\/$/);
	await page.getByRole('article', { name: 'Movies' }).getByRole('link', { name: 'Browse' }).click();

	// Demo mode embedded the library after its first sync, so chat starts
	// with the semantic index ready.
	await expect(page.getByText(/38 of 38 movies ready for chat/)).toBeVisible();
	const elf = (await page.getByRole('link', { name: /^Elf\b/ }).getAttribute('href')) ?? '';
	await mainNav(page).getByRole('link', { name: 'Chat' }).click();
	await expect(page.getByRole('heading', { name: 'What would you like to watch?' })).toBeVisible();
	await expect(page.getByText('Movies · 38 movies')).toBeVisible();
	// With one library the composer names it instead of offering a choice.
	await expect(page.getByRole('combobox', { name: 'Chat about' })).toHaveCount(0);
	// A starting point leaves the question ready to edit before the first send.
	await page.getByRole('button', { name: /Find something to watch/ }).click();
	const message = page.getByRole('textbox', { name: 'Message' });
	await expect(message).toBeFocused();
	await expect(message).toHaveValue('A thriller for tonight');
	await expect(page).toHaveURL(/\/chat$/);
	await message.fill('Find me some Christmas movies');
	await page.getByRole('button', { name: 'Send' }).click();

	// The new chat gets its own address.
	await expect(page).toHaveURL(/\/chat\/[^/?]+$/);

	// The demo model filters the library, drafts a collection and says so.
	const messages = page.getByRole('list', { name: 'Messages' });
	await expect(messages.getByRole('listitem', { name: 'You' })).toContainText(
		'Find me some Christmas movies'
	);
	// The tool calls fold into one quiet line on the answer, with no tool names.
	const answer = messages.getByRole('listitem', { name: 'Mithrandir' });
	await expect(answer).toContainText(
		'Looked through Movies for movies labeled Christmas · 7 movies'
	);
	await expect(messages).not.toContainText('filter_library');
	await expect(answer).toContainText(
		'I drafted Christmas Classics with the seven Christmas movies in your library.'
	);
	// Debug is off until the owner turns it on in Settings.
	await expect(answer.getByRole('button', { name: 'Debug' })).toHaveCount(0);
	await expect(messages.getByRole('listitem', { name: 'You' }).getByRole('link')).toHaveCount(0);
	const draft = answer.getByRole('article', { name: 'Draft: Christmas Classics' });
	// The draft comes last, below the words that explain it.
	await expect(answer.locator(':scope > :last-child')).toHaveAttribute(
		'aria-label',
		'Draft: Christmas Classics'
	);
	const items = draft.getByRole('list', { name: 'Items' }).getByRole('listitem');
	await expect(items).toHaveCount(7);
	await expect(items).toContainText(['Elf (2003)']);
	await expect(items.getByRole('link', { name: 'Elf (2003)' })).toHaveAttribute('href', elf);
	await expect(items.first().locator('img')).toHaveAttribute('src', /\/api\/v1\/items\/.+\/poster/);
	const conversations = page.getByRole('navigation', { name: 'Conversations' });
	const listed = conversations.getByRole('region', { name: 'Today' }).getByRole('listitem');
	await expect(listed.getByRole('link', { name: 'Christmas movies', exact: true })).toBeVisible();
	// Movies is the only library turned on, so the row names no library.
	await expect(listed).toHaveText(/^\s*Christmas movies\s*$/);
	// Its delete button is a trash icon that names the chat. Under the pointer
	// it shows the hand and turns the theme's danger red.
	const trash = listed.getByRole('button', { name: 'Delete Christmas movies' });
	await expect(trash).toBeVisible();
	const danger = await page.evaluate(() => {
		const probe = document.body.appendChild(document.createElement('span'));
		probe.style.color = 'var(--danger)';
		const { color } = getComputedStyle(probe);
		probe.remove();
		return color;
	});
	await trash.hover();
	await expect(trash).toHaveCSS('cursor', 'pointer');
	await expect(trash).toHaveCSS('color', danger);
	await expect(page.getByRole('heading', { name: 'Christmas movies', exact: true })).toBeVisible();

	// Reloading the address opens the same conversation.
	await page.reload();
	await expect(page.getByRole('heading', { name: 'Christmas movies', exact: true })).toBeVisible();
	await expect(messages.getByRole('listitem', { name: 'You' })).toContainText(
		'Find me some Christmas movies'
	);

	// On a phone the conversation list is a drawer from the header, and the
	// composer stays pinned above the tabs.
	await page.setViewportSize({ width: 390, height: 844 });
	await expect(conversations).toBeHidden();
	await page.getByRole('button', { name: 'Conversations' }).click();
	const drawer = page.getByRole('dialog', { name: 'Conversations' });
	await expect(drawer.getByRole('link', { name: 'Christmas movies', exact: true })).toBeVisible();
	await drawer.getByRole('link', { name: 'Christmas movies', exact: true }).click();
	await expect(drawer).toBeHidden();
	await expect(page.getByRole('textbox', { name: 'Message' })).toBeInViewport();
	await page.setViewportSize({ width: 1280, height: 720 });

	// Send to review stages the draft into the review queue.
	await draft.getByRole('button', { name: 'Send to review' }).click();
	await expect(draft.getByText('In review', { exact: true })).toBeVisible();
	await draft.getByRole('link', { name: 'Open in Review' }).click();
	await expect(page).toHaveURL(/\/review\/[^/]+$/);
	await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Christmas Classics');
	await expect(page.getByText(/suggested by chat/)).toBeVisible();
	await expect(page.getByRole('list', { name: 'Titles' }).getByRole('listitem')).toHaveCount(7);
	await expect(
		page.getByRole('list', { name: 'Proposals' }).getByRole('link', { name: 'Christmas Classics' })
	).toBeVisible();
});

test('the owner turns Debug on, saves a snapshot of a chat, copies it and deletes it', async ({
	page,
	context
}) => {
	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page).toHaveURL(/:\d+\/$/);

	await page.goto('/settings/debug');
	const toggle = page.getByRole('switch', { name: 'Debug button in chat' });
	await expect(toggle).toHaveAttribute('aria-checked', 'false');
	await toggle.click();
	await expect(toggle).toHaveAttribute('aria-checked', 'true');

	// The chat from the test before now offers Debug under its answer.
	await page.goto('/chat');
	await page
		.getByRole('navigation', { name: 'Conversations' })
		.getByRole('link', { name: 'Christmas movies', exact: true })
		.click();
	const answer = page
		.getByRole('list', { name: 'Messages' })
		.getByRole('listitem', { name: 'Mithrandir' });
	await answer.getByRole('button', { name: 'Debug' }).click();
	await expect(answer.getByRole('status')).toHaveText('Debug snapshot saved.');
	await answer.getByRole('link', { name: 'Open it' }).click();

	await expect(page).toHaveURL(/\/settings\/debug\/snapshots\/[^/]+$/);
	await expect(page.getByRole('heading', { name: 'Christmas movies', exact: true })).toBeVisible();
	const turn = page.getByRole('list', { name: 'Turns' }).getByRole('listitem', { name: 'Turn 1' });
	await expect(turn).toContainText('Find me some Christmas movies');
	await expect(turn.getByRole('list', { name: 'Tools' })).toContainText('filter_library');
	await page.getByRole('button', { name: 'Copy all as text' }).click();
	await expect(page.getByRole('button', { name: 'Copied' })).toBeVisible();
	const copied = await page.evaluate(() => navigator.clipboard.readText());
	expect(copied).toContain('Chat: Christmas movies');
	expect(copied).toContain('call filter_library');
	expect(copied).not.toContain(ownerServerToken);

	// Settings › Debug lists it; Delete all asks once, then clears the list.
	await page.getByRole('link', { name: 'Debug', exact: true }).first().click();
	await expect(page.getByRole('list', { name: 'Snapshots' }).getByRole('listitem')).toHaveCount(1);
	await page.getByRole('button', { name: 'Delete all' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Delete all' }).click();
	await expect(page.getByText('No snapshots yet')).toBeVisible();
	await toggle.click();
	await expect(toggle).toHaveAttribute('aria-checked', 'false');
});

test('the top bar has no library picker, old links still work, and the version is in About', async ({
	page,
	request
}) => {
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page).toHaveURL(/:\d+\/$/);

	// No page picks a library in the top bar. Collections leads to the
	// library's films, and a new chat is about the only library.
	const topBar = page.getByRole('banner');
	await expect(topBar.getByRole('combobox')).toHaveCount(0);
	// Settings is the last tab, not a separate gear button.
	await expect(mainNav(page).getByRole('link')).toHaveText([
		'Home',
		'Chat',
		/^Review/,
		'Collections',
		'Activity',
		'Settings'
	]);
	await expect(topBar.getByRole('link', { name: 'Settings' })).toHaveCount(1);
	await mainNav(page).getByRole('link', { name: 'Collections' }).click();
	await expect(page).toHaveURL(/\/collections$/);
	await page.getByRole('button', { name: 'Browse media' }).click();
	await page.getByRole('list', { name: 'Libraries' }).getByRole('link', { name: 'Movies' }).click();
	await expect(page).toHaveURL(/\/libraries\/[^/]+$/);
	await expect(page.getByRole('heading', { name: 'Movies', exact: true })).toBeVisible();
	await expect(mainNav(page).getByRole('link', { name: 'Collections' })).toHaveAttribute(
		'aria-current',
		'page'
	);
	await expect(topBar.getByRole('combobox')).toHaveCount(0);
	const movies = new URL(page.url()).pathname.split('/').pop();
	await mainNav(page).getByRole('link', { name: 'Chat' }).click();
	await expect(page.getByRole('heading', { name: 'What would you like to watch?' })).toBeVisible();
	await expect(page.getByText(/^Movies · \d+ movies$/)).toBeVisible();
	await expect(topBar.getByRole('combobox')).toHaveCount(0);

	// Bookmarks from before the redesign land on the new places. Review, side
	// by side, then opens its first waiting proposal.
	for (const [from, to, heading] of [
		['/servers', /\/settings\/servers$/, 'Plex servers'],
		['/admin/users', /\/settings\/people$/, 'People'],
		['/admin/models', /\/settings\/models$/, 'AI models'],
		['/proposals', /\/review\/[^/]+$/, 'Review']
	] as const) {
		await page.goto(from);
		await expect(page).toHaveURL(to);
		await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible();
	}
	await page.goto(`/libraries/${movies}/chat`);
	await expect(page).toHaveURL(/\/chat\?library=/);
	await expect(page.getByText(/^Movies · \d+ movies$/)).toBeVisible();
	// So do the library list and collection links from before the Collections tab.
	await page.goto('/libraries');
	await expect(page).toHaveURL(/\/collections$/);
	await page.goto(`/libraries/${movies}/outputs`);
	await expect(page).toHaveURL(new RegExp(`/collections\\?library=${movies}$`));
	await expect(page.getByRole('heading', { name: 'Collections', exact: true })).toBeVisible();
	// A hand-typed old chat link with a malformed escape names no library,
	// but still lands on Chat rather than a blank page (#232).
	await page.goto('/libraries/%E0/chat');
	await expect(page).toHaveURL(/\/chat$/);
	await expect(page.getByRole('heading', { name: 'What would you like to watch?' })).toBeVisible();

	// The server version moved from the footer to Settings › About.
	const { version } = (await (await request.get('/api/v1/version')).json()) as { version: string };
	await mainNav(page).getByRole('link', { name: 'Settings' }).click();
	await page
		.getByRole('navigation', { name: 'Settings' })
		.getByRole('link', { name: 'About' })
		.click();
	await expect(page.getByTestId('server-version')).toContainText(version);
	// The wizard heads the page, over the name and the tagline.
	await expect(page.getByRole('heading', { name: 'About', exact: true })).toBeAttached();
	await expect(page.getByRole('main').getByTestId('brand-wizard')).toBeVisible();
	await expect(page.getByRole('main').getByText('Mithrandir', { exact: true })).toBeVisible();
	await expect(page.getByText('Your personal AI curator for Plex.')).toBeVisible();
	await expect(page.getByRole('contentinfo')).toHaveCount(0);
	// About also links the licences Mithrandir ships with.
	await expect(page.getByRole('link', { name: 'Third-party licenses' })).toHaveAttribute(
		'href',
		'/api/v1/licences/THIRD_PARTY_NOTICES'
	);

	// On a phone the places move to a tab bar; the logo stays on top.
	await page.setViewportSize({ width: 390, height: 844 });
	await expect(mainNav(page)).toBeHidden();
	const tabs = page.getByRole('navigation', { name: 'Tabs' });
	await expect(tabs.getByRole('link')).toHaveText(['Home', 'Chat', /^Review/, 'Collections']);
	await expect(topBar.getByRole('combobox')).toHaveCount(0);
	await tabs.getByRole('link', { name: 'Collections' }).click();
	await expect(page.getByRole('heading', { name: 'Collections', exact: true })).toBeVisible();
	await tabs.getByRole('link', { name: 'Home' }).click();
	await expect(page.getByRole('heading', { name: 'Your libraries' })).toBeVisible();
});

test('Home shows what waits for review and each library, and asks in a new chat', async ({
	page
}) => {
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page).toHaveURL(/:\d+\/$/);
	await expect(page.getByRole('heading', { name: /What are we watching\?/ })).toBeVisible();

	// What auto-categorize and chat staged in any library waits here, each
	// card naming its library.
	const waiting = page.getByRole('region', { name: 'Waiting for you' });
	await expect(waiting).toContainText('2 proposals waiting in Movies');
	const potter = waiting.getByRole('article', { name: 'Harry Potter' });
	await expect(potter).toContainText('Movies · Collection');
	await waiting
		.getByRole('article', { name: 'Christmas Classics' })
		.getByRole('link', { name: 'Look closer' })
		.click();
	await expect(page).toHaveURL(/\/review\/[^/]+$/);
	await expect(
		page.getByRole('heading', { name: 'Christmas Classics', exact: true })
	).toBeVisible();
	await mainNav(page).getByRole('link', { name: 'Home' }).click();

	// Approve straight from Home.
	await potter.getByRole('button', { name: 'Approve for later' }).click();
	await expect(page.getByRole('status')).toContainText(
		'“Harry Potter” approved for later. Nothing changed in Plex.'
	);
	await expect(potter).toHaveCount(0);
	await expect(waiting).toContainText('1 proposal waiting in Movies');

	// The library's card; Home shows no row of posters.
	const movies = page.getByRole('article', { name: 'Movies' });
	await expect(movies).toContainText('38 of 38');
	// At the desktop breakpoint the library name still needs room beside its count.
	await page.setViewportSize({ width: 768, height: 900 });
	const browse = movies.getByRole('link', { name: 'Browse Movies' });
	expect(await browse.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
	await expect(page.getByRole('heading', { name: 'From your library' })).toHaveCount(0);

	// Asking opens a new chat with the question on its way. (The demo model
	// answers it as it did the first time; the chat tests check replies.)
	await page.getByRole('button', { name: 'Something silent and funny' }).click();
	const box = page.getByRole('textbox', { name: 'Ask about Movies' });
	await expect(box).toHaveValue('Something silent and funny');
	await box.fill('Find me some Christmas movies');
	await page.getByRole('button', { name: 'Ask', exact: true }).click();
	await expect(page).toHaveURL(/\/chat\/[^/?]+$/);
	const messages = page.getByRole('list', { name: 'Messages' });
	await expect(messages.getByRole('listitem', { name: 'You' })).toContainText(
		'Find me some Christmas movies'
	);
});

test('opening a chat, from the list or a reload, lands on its latest message', async ({ page }) => {
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page).toHaveURL(/:\d+\/$/);
	// A short window, so the Christmas chat's draft runs past its bottom.
	await page.setViewportSize({ width: 1280, height: 560 });
	await mainNav(page).getByRole('link', { name: 'Chat' }).click();
	await expect(page.getByRole('heading', { name: 'What would you like to watch?' })).toBeVisible();

	// The list holds the Christmas chat and, newest first, the one Home
	// started, which asked the same question and got the same title.
	const today = page
		.getByRole('navigation', { name: 'Conversations' })
		.getByRole('region', { name: 'Today' });
	const christmas = today.getByRole('link', { name: 'Christmas movies', exact: true }).last();
	const fromHome = today.getByRole('listitem').first().getByRole('link');
	const latest = page
		.getByRole('list', { name: 'Messages' })
		.getByText(/^I drafted Christmas Classics/);

	await christmas.click();
	await expect(christmas).toHaveAttribute('aria-current', 'page');
	await expect(latest).toBeInViewport();
	await expect.poll(() => scrolledToEnd(page)).toBe(true);

	// Switching to the other chat and back lands on the latest again. The
	// other chat holds the same reply, so wait for the switch back to land
	// before judging where it scrolled.
	await fromHome.click();
	await expect(christmas).not.toHaveAttribute('aria-current', 'page');
	await christmas.click();
	await expect(christmas).toHaveAttribute('aria-current', 'page');
	await expect(latest).toBeInViewport();
	await expect.poll(() => scrolledToEnd(page)).toBe(true);

	// So does reloading it after scrolling back to the top.
	await page.evaluate(() => window.scrollTo(0, 0));
	await expect.poll(() => page.evaluate(() => window.scrollY)).toBe(0);
	await page.reload();
	await expect(latest).toBeInViewport();
	await expect.poll(() => scrolledToEnd(page)).toBe(true);
	await page.setViewportSize({ width: 1280, height: 720 });
});

/** Whether the window shows the end of a page that is longer than it. */
function scrolledToEnd(page: Page) {
	return page.evaluate(() => {
		const end = document.documentElement.scrollHeight - window.innerHeight;
		return end > 0 && Math.abs(window.scrollY - end) <= 1;
	});
}

test('the owner rejects a proposal and deletes it for good', async ({ page }) => {
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page).toHaveURL(/:\d+\/$/);

	await mainNav(page)
		.getByRole('link', { name: /^Review/ })
		.click();
	const queue = page.getByRole('list', { name: 'Proposals' });
	await queue.getByRole('link', { name: 'Christmas Classics' }).click();
	await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Christmas Classics');
	await page.getByRole('button', { name: 'Reject', exact: true }).click();
	await expect(page.getByRole('button', { name: 'Rejected 1' })).toBeVisible();

	// Delete asks once, then the proposal leaves Rejected, and the first
	// proposal still waiting opens in its place.
	await page.getByRole('button', { name: 'Delete', exact: true }).click();
	const dialog = page.getByRole('dialog', { name: 'Delete proposal?' });
	await expect(dialog).toContainText('Delete “Christmas Classics”? It goes away for good.');
	await dialog.getByRole('button', { name: 'Delete' }).click();
	await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Harry Potter');
	await expect(page).toHaveURL(/\/review\/[^/]+$/);
	await page.getByRole('button', { name: 'Rejected 0' }).click();
	await expect(page.getByText('Nothing has been rejected.')).toBeVisible();
	await page.reload();
	await page.getByRole('button', { name: 'Rejected 0' }).click();
	await expect(page.getByText('Nothing has been rejected.')).toBeVisible();
});
