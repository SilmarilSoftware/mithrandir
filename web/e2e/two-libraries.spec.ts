import { expect, test } from './fixtures';
import { fitsTheScreen, signInWithPlex } from './demo';

// Nothing auto-categorizes on its own (#401), and Auto-categorize on one
// library's card runs that library only (#396). On its own fresh demo
// server, where the owner organises both of the demo's movie libraries.

test('Auto-categorize on one library leaves the other library alone', async ({ page }) => {
	await page.goto('/');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page.getByRole('heading', { name: 'Welcome, Demo Owner' })).toBeVisible();
	await page
		.getByRole('region', { name: 'Connect your Plex server' })
		.getByRole('listitem', { name: 'Demo Plex Server' })
		.getByRole('button', { name: 'Connect' })
		.click();
	await page
		.getByRole('region', { name: 'Connect your Plex server' })
		.getByRole('button', { name: 'Continue', exact: true })
		.click();
	const pick = page.getByRole('region', { name: 'Pick the libraries to organise' });
	await pick.getByRole('switch', { name: 'Organise Movies' }).click();
	await pick.getByRole('switch', { name: 'Organise Shorts' }).click();
	await pick.getByRole('button', { name: 'Continue with 2 libraries' }).click();
	await expect(pick).toContainText('Organising 2 libraries.');

	// Nothing auto-categorizes on its own once each library synced and indexed.
	// Two libraries take a while, so wait for each card to finish.
	await page.goto('/');
	const movies = page.getByRole('article', { name: 'Movies' });
	const shorts = page.getByRole('article', { name: 'Shorts' });
	for (const card of [movies, shorts]) {
		await expect(card).not.toContainText('Never', { timeout: 20_000 });
		await expect(card.getByRole('status')).toHaveCount(0, { timeout: 20_000 });
		await expect(card).toContainText('not auto-categorized yet');
	}

	// Each row's menu shows whole, over the table's rounded card, which clips
	// its overflow: the item's bottom edge is the topmost thing on the page.
	for (const [card, name] of [
		[movies, 'Movies'],
		[shorts, 'Shorts']
	] as const) {
		await card.getByRole('button', { name: `More for ${name}` }).click();
		const item = card.getByRole('button', { name: 'Auto-categorize' });
		await expect(item).toBeVisible();
		expect(await item.evaluate(onTop)).toBe(true);
		await page.keyboard.press('Escape');
	}

	await movies.getByRole('button', { name: 'More for Movies' }).click();
	await movies.getByRole('button', { name: 'Auto-categorize' }).click();
	await expect(movies).not.toContainText('not auto-categorized yet');

	// Shorts ran nothing.
	await expect(shorts).toContainText('not auto-categorized yet');
	await expect(shorts.getByRole('status')).toHaveCount(0);

	// A filter can keep an open proposal, but must never leave another
	// library's or tab's actions beside the filtered queue.
	await page
		.getByRole('navigation', { name: 'Main' })
		.getByRole('link', { name: /^Review/ })
		.click();
	const library = page.getByRole('combobox', { name: 'Library' });
	const proposal = page.getByRole('link', { name: 'The Lord of the Rings' });
	const add = page.getByRole('button', { name: 'Add to Plex' });
	await proposal.click();
	await expect(add).toBeVisible();
	await library.click();
	await page.getByRole('option', { name: 'Movies', exact: true }).click();
	await expect(proposal).toHaveAttribute('aria-current', 'page');
	await expect(add).toBeVisible();

	const inPlex = page.getByRole('button', { name: 'In Plex 0' });
	await inPlex.click();
	await expect(add).toHaveCount(0);
	await expect(page).toHaveURL(/\/review$/);
	await expect(inPlex).toHaveAttribute('aria-pressed', 'true');
	await expect(inPlex).toBeFocused();

	await page.getByRole('button', { name: 'Waiting 2' }).click();
	await proposal.click();
	await expect(add).toBeVisible();
	await library.click();
	await page.getByRole('option', { name: 'Shorts', exact: true }).click();
	await expect(page.getByRole('button', { name: 'Waiting 0' })).toBeVisible();
	await expect(add).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Reject', exact: true })).toHaveCount(0);
	await expect(page).toHaveURL(/\/review$/);
	await expect(library).toBeFocused();

	// Back restores a matching queue alongside the reopened proposal.
	await page.goBack();
	await expect(proposal).toHaveAttribute('aria-current', 'page');
	await expect(add).toBeVisible();

	// On Collections, changing libraries keeps the other filters. Alien Night
	// belongs to Movies, so it drops out in Shorts and returns with Back.
	await page.setViewportSize({ width: 768, height: 844 });
	await fitsTheScreen(page);
	await page.setViewportSize({ width: 390, height: 844 });
	await page
		.getByRole('navigation', { name: 'Tabs' })
		.getByRole('link', { name: 'Collections' })
		.click();
	await expect(library).toHaveText('All libraries');
	const playlists = page.getByRole('button', { name: 'Playlists' });
	await playlists.click();
	const search = page.getByRole('searchbox', { name: 'Find a playlist' });
	await search.fill('alien');
	const alien = page.getByRole('button', { name: 'Adopt Alien Night' });
	await expect(alien).toBeVisible();
	await fitsTheScreen(page);

	await library.click();
	await page.getByRole('option', { name: 'Shorts', exact: true }).click();
	await expect(page).toHaveURL(/\/collections\?library=[^&]+$/);
	await expect(library).toHaveText('Shorts');
	await expect(library).toBeFocused();
	await expect(playlists).toHaveAttribute('aria-pressed', 'true');
	await expect(search).toHaveValue('alien');
	await expect(alien).toHaveCount(0);
	await expect(page.getByText('Nothing matches')).toBeVisible();
	await fitsTheScreen(page);

	// Browse media is independent of the library filter, even without results.
	const browse = page.getByRole('button', { name: 'Browse media' });
	await browse.click();
	const links = page.getByRole('list', { name: 'Libraries' });
	await expect(links.getByRole('link', { name: 'Movies' })).toBeVisible();
	await expect(links.getByRole('link', { name: 'Shorts' })).toBeVisible();
	await fitsTheScreen(page);
	await page.keyboard.press('Escape');
	await expect(browse).toBeFocused();
	await expect(links).toBeHidden();
	await expect(library).toHaveText('Shorts');

	await page.goBack();
	await expect(page).toHaveURL(/\/collections$/);
	await expect(library).toHaveText('All libraries');
	await expect(alien).toBeVisible();
});

/** Whether nothing covers or clips the bottom edge of the element. */
function onTop(el: Element) {
	const r = el.getBoundingClientRect();
	const hit = document.elementFromPoint(r.left + r.width / 2, r.bottom - 2);
	return hit !== null && el.contains(hit);
}
