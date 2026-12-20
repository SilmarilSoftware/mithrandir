import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import { adoptServerLog as log } from '../playwright.config';
import { friendServerToken, plexCollections, plexItems, plexPost, signInWithPlex } from './demo';

// First-time setup offers the collections and playlists people already made
// in Plex (#391), on its own fresh demo server. In Plex, the owner made two
// collections (and the demo's Alien Night playlist), and the friend made a
// playlist of their own. The owner adopts the two collections in setup; the
// friend sees only their playlist.
//
// Then the owner names the adopted collection in chat with an @ mention and
// adds films to it through Review, as the README's demo GIF shows. The second
// test needs the first one's adopted collection, so they run in order.

test.describe.configure({ mode: 'serial' });

const adoptStep = 'Your collections and playlists in Plex';

/**
 * Connects the demo server and, for the admin, picks Movies and the models;
 * then the adopt step opens, before First look.
 */
async function connect(page: Page, admin: boolean) {
	const connect = page.getByRole('region', { name: 'Connect your Plex server' });
	await connect
		.getByRole('listitem', { name: 'Demo Plex Server' })
		.getByRole('button', { name: 'Connect', exact: true })
		.click();
	await connect.getByRole('button', { name: 'Continue', exact: true }).click();
	if (admin) {
		const pick = page.getByRole('region', { name: 'Pick the libraries to organize' });
		await pick.getByRole('switch', { name: 'Organize Movies' }).click();
		await pick.getByRole('button', { name: 'Continue with 1 library' }).click();
		await page
			.getByRole('region', { name: 'Choose an AI model' })
			.getByRole('button', { name: 'Continue', exact: true })
			.click();
	}
	const adopt = page.getByRole('region', { name: adoptStep });
	await expect(adopt.getByRole('button', { name: new RegExp(adoptStep) })).toHaveAttribute(
		'aria-expanded',
		'true'
	);
	// The list fills once the library's first sync is in.
	await expect(adopt.getByRole('button', { name: /^Movies / })).toBeVisible({ timeout: 20_000 });
	return adopt;
}

test('setup offers what was made in Plex: the owner adopts two collections, a friend sees only their playlist', async ({
	page,
	browser,
	baseURL,
	request
}) => {
	test.slow();
	// Made in Plex before anyone signs in, so the first syncs see them.
	await plexPost(
		request,
		log,
		`/library/collections?type=1&smart=0&sectionId=1&title=Alien%20Anthology&uri=${plexItems('119', '120', '121')}`
	);
	await plexPost(
		request,
		log,
		`/library/collections?type=1&smart=0&sectionId=1&title=Marvel%20Favourites&uri=${plexItems('111', '114', '115')}`
	);
	await plexPost(
		request,
		log,
		`/playlists?type=video&smart=0&title=Friday%20Night&uri=${plexItems('115', '116')}`,
		friendServerToken
	);

	// The owner sets up; before First look comes the adopt step, all
	// selected, so a first auto-categorize run sees what they adopt.
	await page.goto('/');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page.getByRole('heading', { name: 'Welcome, Demo Owner' })).toBeVisible();
	const adopt = await connect(page, true);
	// Each library's drawer starts closed; open Movies to pick through it.
	await adopt.getByRole('button', { name: /^Movies / }).click();
	const movies = adopt.getByRole('list', { name: 'Movies' });
	await expect(movies.getByRole('listitem')).toHaveCount(3);
	for (const name of ['Alien Anthology', 'Marvel Favourites', 'Alien Night']) {
		await expect(movies.getByRole('checkbox', { name })).toBeChecked();
	}
	await expect(movies.getByRole('listitem', { name: 'Alien Anthology' })).toContainText('3 movies');
	await movies.getByRole('checkbox', { name: 'Alien Night' }).uncheck();
	await adopt.getByRole('button', { name: 'Adopt 2 collections' }).click();

	// Adopting moves on to First look, and First look to the webhook step;
	// the two are managed outputs now, and the playlist left out waits under
	// Made in Plex.
	const look = page.getByRole('region', { name: 'First look' });
	await expect(look.getByRole('button', { name: /First look/ })).toHaveAttribute(
		'aria-expanded',
		'true'
	);
	await expect(adopt).toContainText('You can adopt the rest from Collections.');
	await expect(look.getByRole('button', { name: 'Continue', exact: true })).toBeEnabled({
		timeout: 20_000
	});
	await look.getByRole('button', { name: 'Continue', exact: true }).click();
	await expect(
		page
			.getByRole('region', { name: 'Get new movies and shows right away' })
			.getByRole('button', { name: /Get new movies and shows/ })
	).toHaveAttribute('aria-expanded', 'true');
	await page.goto('/collections');
	const outputs = page.getByRole('list', { name: 'Collections and playlists' });
	await expect(outputs.getByRole('link')).toHaveCount(2);
	await expect(outputs.getByRole('link', { name: 'Alien Anthology' })).toHaveAccessibleDescription(
		'Collection · 3 movies'
	);
	await expect(
		outputs.getByRole('link', { name: 'Marvel Favourites' })
	).toHaveAccessibleDescription('Collection · 3 movies');
	await expect(
		page.getByRole('list', { name: 'Made in Plex' }).getByRole('listitem', { name: 'Alien Night' })
	).toBeVisible();

	// The owner invites a friend.
	await page.goto('/settings/people');
	await page.getByRole('button', { name: 'Create invitation link' }).click();
	const invitation = (await page.getByTestId('invitation-link').textContent()) ?? '';
	expect(invitation).toContain('/invite#');

	// The friend sets up and is offered only their own playlist: no
	// collection, and none of the owner's playlists.
	const friendContext = await browser.newContext({ baseURL });
	const friend = await friendContext.newPage();
	await friend.goto(invitation);
	await signInWithPlex(friend, 'Demo Friend');
	await expect(friend).not.toHaveURL(/\/invite/);
	await friend.goto('/welcome');
	const theirs = await connect(friend, false);
	await theirs.getByRole('button', { name: /^Movies / }).click();
	await expect(theirs.getByRole('listitem')).toHaveCount(1);
	await expect(
		theirs.getByRole('list', { name: 'Movies' }).getByRole('checkbox', { name: 'Friday Night' })
	).toBeChecked();
	await theirs.getByRole('button', { name: 'Adopt 1 playlist' }).click();
	await expect(theirs).toContainText('Nothing left to adopt.');
	await friend.goto('/collections');
	const friendOutputs = friend.getByRole('list', { name: 'Collections and playlists' });
	await expect(friendOutputs.getByRole('link')).toHaveCount(1);
	await expect(
		friendOutputs.getByRole('link', { name: 'Friday Night' })
	).toHaveAccessibleDescription(/^Playlist · 2 movies/);
	await friendContext.close();
});

test('the owner @ mentions an adopted collection in chat and adds the movies chat finds to it', async ({
	page,
	request
}) => {
	await page.goto('/');
	await signInWithPlex(page, 'Demo Owner');
	await expect(
		page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Chat' })
	).toBeVisible();
	await page.goto('/chat');

	// Typing @ offers the library's collections; picking one names it.
	const box = page.getByRole('textbox', { name: 'Message' });
	await box.click();
	await page.keyboard.type('@Ali');
	await page
		.getByRole('listbox', { name: 'Mention' })
		.getByRole('option', { name: /Alien Anthology/ })
		.click();
	await page.keyboard.type('add the prequels and Romulus');
	await expect(box).toHaveValue('@Alien Anthology add the prequels and Romulus');
	await page.getByRole('button', { name: 'Send' }).click();

	// The sent message links the collection. The demo model finds four films
	// and drafts an addition; Alien is in the collection already, so the
	// draft adds the other three.
	const messages = page.getByRole('list', { name: 'Messages' });
	await expect(
		messages.getByRole('listitem', { name: 'You' }).getByRole('link', { name: '@Alien Anthology' })
	).toBeVisible();
	const draft = messages.getByRole('article', { name: /Add 3 movies to Alien Anthology/ });
	await expect(draft.getByRole('list', { name: 'Items' }).getByRole('listitem')).toHaveText([
		/Prometheus \(2012\)/,
		/Alien: Covenant \(2017\)/,
		/Alien: Romulus \(2024\)/
	]);

	// Review marks it as an addition, and Plex changes only on Add it.
	await draft.getByRole('button', { name: 'Send to review' }).click();
	await draft.getByRole('link', { name: 'Open in Review' }).click();
	await expect(
		page.getByRole('heading', { name: 'Add 3 movies to Alien Anthology' })
	).toBeVisible();
	expect(
		(await plexCollections(request, log)).find((c) => c.title === 'Alien Anthology')?.items
	).toHaveLength(3);
	await page.getByRole('button', { name: 'Add to collection' }).click();
	await page
		.getByRole('dialog', { name: 'Add to Plex?' })
		.getByRole('button', { name: 'Add it' })
		.click();
	await expect(page.getByText('These movies are in Alien Anthology in Plex.')).toBeVisible();
	const anthology = (await plexCollections(request, log)).find(
		(c) => c.title === 'Alien Anthology'
	);
	expect(anthology?.items.toSorted()).toEqual(
		['Alien', 'Aliens', 'Alien 3', 'Prometheus', 'Alien: Covenant', 'Alien: Romulus'].toSorted()
	);
});
