import { expect, test } from '@playwright/test';
import { signInWithPlex } from './demo';

// Auto-categorize on one library's card runs that library only (#396). On
// its own fresh demo server, where the owner organises both of the demo's
// movie libraries.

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

	// The first sync and index start each library's first categorization.
	await page.goto('/');
	const movies = page.getByRole('article', { name: 'Movies' });
	const shorts = page.getByRole('article', { name: 'Shorts' });
	for (const card of [movies, shorts]) {
		await expect(card.getByText('Auto-categorized after sync')).toBeVisible();
		await expect(card.getByRole('status')).toHaveCount(0);
	}
	const lastRun = async (title: string) => {
		const home = (await (await page.request.get('/api/v1/home')).json()) as {
			libraries: { title: string; lastCategorize?: { jobId: string } }[];
		};
		return home.libraries.find((l) => l.title === title)?.lastCategorize?.jobId;
	};
	const shortsRun = await lastRun('Shorts');
	const moviesRun = await lastRun('Movies');

	await movies.getByRole('button', { name: 'Auto-categorize' }).click();
	await expect(movies.getByText('Auto-categorized', { exact: true })).toBeVisible();
	expect(await lastRun('Movies')).not.toBe(moviesRun);

	// Shorts ran nothing new.
	await expect(shorts.getByText('Auto-categorized after sync')).toBeVisible();
	await expect(shorts.getByRole('status')).toHaveCount(0);
	expect(await lastRun('Shorts')).toBe(shortsRun);
});
