import { expect, test } from './fixtures';

test('the sign-in page shows the server version from the API', async ({ page, request }) => {
	const res = await request.get('/api/v1/version');
	expect(res.ok()).toBe(true);
	const { version } = (await res.json()) as { version: string };
	expect(version).not.toBe('');

	// The page asks the server whether it is set up yet; until another test's
	// owner signs in, it also shows a "Set up Mithrandir" heading.
	await page.goto('/');
	await expect(page.getByRole('heading', { name: 'Mithrandir', exact: true })).toBeVisible();
	await expect(page.getByTestId('server-version')).toContainText(version);
});

test('a deep link is served the app shell, which routes it in the browser', async ({ page }) => {
	const res = await page.goto('/no/such/route');
	expect(res?.status()).toBe(200);
	// No page exists at this path yet, so the client router shows its 404.
	await expect(page.getByRole('heading', { name: '404' })).toBeVisible();
});

test('the server serves the licence notices it ships with as text', async ({ request }) => {
	const res = await request.get('/api/v1/licences/THIRD_PARTY_NOTICES');
	expect(res.ok()).toBe(true);
	expect(res.headers()['content-type']).toBe('text/plain; charset=utf-8');
	expect(await res.text()).toContain('Third-party notices for Mithrandir');
});
