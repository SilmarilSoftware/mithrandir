import { expect, test } from '@playwright/test';
import { signInWithPlex } from './demo';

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
});

/** Whether nothing covers or clips the bottom edge of the element. */
function onTop(el: Element) {
	const r = el.getBoundingClientRect();
	const hit = document.elementFromPoint(r.left + r.width / 2, r.bottom - 2);
	return hit !== null && el.contains(hit);
}
