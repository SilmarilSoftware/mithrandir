import { expect, test } from '@playwright/test';
import { signInWithPlex } from './demo';

// A hosted demo, such as the one on Railway, has no reachable logs, and needs
// none: on its own fresh demo server the first Plex server owner to sign in
// becomes the admin. The demo friend owns no server, so they cannot.

test('only the demo owner can set the demo up, and becomes the admin', async ({ page }) => {
	await page.goto('/');
	await expect(page.getByRole('heading', { name: 'Set up Mithrandir' })).toBeVisible();

	await signInWithPlex(page, 'Demo Friend');
	await expect(page.getByRole('alert')).toContainText('doesn’t own a Plex server');

	await signInWithPlex(page, 'Demo Owner');
	await expect(page.getByRole('heading', { name: 'Welcome, Demo Owner' })).toBeVisible();

	// Signed in as the admin: the admin-only settings answer.
	const session = await page.request.get('/api/v1/auth/session');
	expect(((await session.json()) as { user: { role: string } }).user.role).toBe('admin');
});
