import type { Page } from '@playwright/test';
import { expect, test } from './fixtures';
import { adoptServerLog as log } from '../playwright.config';
import { friendServerToken, plexItems, plexPost, signInWithPlex } from './demo';

// First-time setup offers the collections and playlists people already made
// in Plex (#391), on its own fresh demo server. In Plex, the owner made two
// collections (and the demo's Silent Horror playlist), and the friend made a
// playlist of their own. The owner adopts the two collections in setup; the
// friend sees only their playlist.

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
		const pick = page.getByRole('region', { name: 'Pick the libraries to organise' });
		await pick.getByRole('switch', { name: 'Organise Movies' }).click();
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
		`/library/collections?type=1&smart=0&sectionId=1&title=Keaton%20Features&uri=${plexItems('102', '103', '104')}`
	);
	await plexPost(
		request,
		log,
		`/library/collections?type=1&smart=0&sectionId=1&title=Chaplin%20Features&uri=${plexItems('107', '108', '120')}`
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
	for (const name of ['Keaton Features', 'Chaplin Features', 'Silent Horror']) {
		await expect(movies.getByRole('checkbox', { name })).toBeChecked();
	}
	await expect(movies.getByRole('listitem', { name: 'Keaton Features' })).toContainText('3 films');
	await movies.getByRole('checkbox', { name: 'Silent Horror' }).uncheck();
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
			.getByRole('region', { name: 'Get new films right away' })
			.getByRole('button', { name: /Get new films/ })
	).toHaveAttribute('aria-expanded', 'true');
	await page.goto('/collections');
	const outputs = page.getByRole('list', { name: 'Collections and playlists' });
	await expect(outputs.getByRole('link')).toHaveCount(2);
	await expect(outputs.getByRole('link', { name: 'Keaton Features' })).toHaveAccessibleDescription(
		'Collection · 3 films'
	);
	await expect(outputs.getByRole('link', { name: 'Chaplin Features' })).toHaveAccessibleDescription(
		'Collection · 3 films'
	);
	await expect(
		page
			.getByRole('list', { name: 'Made in Plex' })
			.getByRole('listitem', { name: 'Silent Horror' })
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
	).toHaveAccessibleDescription(/^Playlist · 2 films/);
	await friendContext.close();
});
