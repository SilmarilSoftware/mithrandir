import { expect, test } from '@playwright/test';
import { signInWithPlex } from './demo';

// A hosted demo, such as the one on Railway, has no reachable logs and so no
// setup link. On its own fresh demo server, the demo owner signs in from the
// plain sign-in page and becomes the admin.

test('the demo owner signs in from the sign-in page and is the admin', async ({ page }) => {
	await page.goto('/');
	await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible();
	await signInWithPlex(page, 'Demo Owner');
	await expect(page.getByRole('heading', { name: 'Welcome, Demo Owner' })).toBeVisible();
	await expect(page.getByText('no Mithrandir user yet')).toBeHidden();

	// Signed in as the admin: the admin-only settings answer.
	const session = await page.request.get('/api/v1/auth/session');
	expect(((await session.json()) as { user: { role: string } }).user.role).toBe('admin');
});
