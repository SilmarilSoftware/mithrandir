import { expect, test } from '@playwright/test';
import { zeroConfigServerLog } from '../playwright.config';
import { setupLink } from './demo';

// `docker run` with no settings: not demo mode, no public URL and no
// deployment key. The server cannot know its address, so it logs the setup
// link as a path; claiming it here makes this address the instance's, and
// another address can then no longer sign in.

test('with no settings, claiming setup teaches Mithrandir its address', async ({
	page,
	baseURL
}) => {
	const link = setupLink(zeroConfigServerLog);
	expect(link).toMatch(/^\/setup#./);
	await page.goto(link);

	// fakeplex approves the PIN on the first poll; its page in the popup is
	// only a placeholder.
	const popup = page.waitForEvent('popup');
	await page.getByRole('button', { name: 'Sign in with Plex' }).click();
	await (await popup).close();
	await expect(page.getByRole('heading', { name: 'Welcome, Demo Owner' })).toBeVisible();
	const session = await page.request.get('/api/v1/auth/session');
	expect(((await session.json()) as { user: { role: string } }).user.role).toBe('admin');

	// The same server under another name is not an address yet.
	const here = new URL(baseURL!);
	const elsewhere = `http://localhost:${here.port}`;
	const known = async (base: string) =>
		(
			(await (await page.request.get(`${base}/api/v1/auth/address`)).json()) as {
				addressKnown: boolean;
			}
		).addressKnown;
	expect(await known(here.origin)).toBe(true);
	expect(await known(elsewhere)).toBe(false);
	const refused = await page.request.post(`${elsewhere}/api/v1/auth/plex/start`, {
		headers: { Origin: elsewhere },
		data: { kind: 'login' }
	});
	expect(refused.status()).toBe(403);
});
