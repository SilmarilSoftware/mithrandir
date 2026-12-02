import { expect, test } from '@playwright/test';
import { zeroConfigServerLog } from '../playwright.config';
import { setupLink } from './demo';

// `docker run` with no settings: not demo mode, no public URL and no
// deployment key. The server cannot know its address, so it logs the setup
// link as a path; claiming it here makes this address the instance's, and
// another address can then no longer sign in until an admin adds it.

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
	// Over plain HTTP the session cookie has no Secure flag, which browsers
	// would refuse on a LAN address.
	const cookie = (await page.context().cookies()).find((c) => c.name === 'mithrandir_session');
	expect(cookie?.secure).toBe(false);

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

	// The admin adds that name in Settings > Network, and it can sign in at
	// once; removing it closes it again.
	await page.goto('/settings/network');
	const list = page.getByRole('list', { name: 'Addresses' });
	const hereItem = list.getByRole('listitem', { name: here.origin });
	await expect(hereItem).toContainText('This address');
	// Plain HTTP on a home network address signs in, and says so.
	await expect(hereItem).toContainText('Not encrypted');
	await page.getByLabel('Add an address').fill(elsewhere);
	await page.getByRole('button', { name: 'Add', exact: true }).click();
	await expect(list.getByRole('listitem', { name: elsewhere })).toBeVisible();
	expect(await known(elsewhere)).toBe(true);
	const allowed = await page.request.post(`${elsewhere}/api/v1/auth/plex/start`, {
		headers: { Origin: elsewhere },
		data: { kind: 'login' }
	});
	expect(allowed.status()).toBe(201);

	await page.getByRole('button', { name: `Remove ${elsewhere}` }).click();
	await expect(list.getByRole('listitem', { name: elsewhere })).toHaveCount(0);
	expect(await known(elsewhere)).toBe(false);
});
