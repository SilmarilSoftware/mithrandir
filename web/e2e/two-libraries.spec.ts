import { expect, test } from '@playwright/test';
import { signInWithPlex } from './demo';

// Nothing auto-categorizes on its own (#401), and Auto-categorize on one
// library's card runs that library only (#396). On its own fresh demo
// server, where the owner organises both of the demo's movie libraries.

test('Auto-categorize on one library card leaves the other library alone', async ({ page }) => {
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
		await expect(card.getByText('Not auto-categorized yet')).toBeVisible();
	}

	await movies.getByRole('button', { name: 'Auto-categorize' }).click();
	await expect(movies.getByText('Auto-categorized', { exact: true })).toBeVisible();
	await expect(movies.getByText('Not auto-categorized yet')).toBeHidden();

	// Shorts ran nothing.
	await expect(shorts.getByText('Not auto-categorized yet')).toBeVisible();
	await expect(shorts.getByRole('status')).toHaveCount(0);
});
