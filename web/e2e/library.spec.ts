import { readFileSync } from 'node:fs';
import { expect, test, type Page } from '@playwright/test';
import { serverLog } from '../playwright.config';

// The whole milestone in a real browser: the built binary in demo mode with
// its in-process fake Plex. Nothing is mocked or intercepted. The tests share
// one server, whose setup link works once, so they run in order.
test.describe.configure({ mode: 'serial' });

/** The setup link the server logged at startup. */
function setupLink(): string {
	for (const line of readFileSync(serverLog, 'utf8').split('\n')) {
		if (!line.includes('setup_link')) continue;
		return (JSON.parse(line) as { setup_link: string }).setup_link;
	}
	throw new Error(`no setup link in ${serverLog}`);
}

/** Clicks Sign in with Plex and approves as account on fake Plex's page. */
async function signInWithPlex(page: Page, account: string) {
	const popup = page.waitForEvent('popup');
	await page.getByRole('button', { name: 'Sign in with Plex' }).click();
	await (await popup).getByRole('button', { name: account }).click();
}

test('the owner claims setup, is guided through connecting and syncing, and finds a movie', async ({
	page
}) => {
	await page.goto(setupLink());
	await expect(page.getByRole('heading', { name: 'Set up Mithrandir' })).toBeVisible();
	await signInWithPlex(page, 'Demo Owner');
	await expect(page.getByTestId('signed-in-user')).toHaveText('Demo Owner');

	// The first sign-in lands on setup, which walks through connecting a
	// server and following its sync. Demo mode comes with its models set.
	await expect(page.getByRole('heading', { name: 'Welcome, Demo Owner' })).toBeVisible();
	const server = page
		.getByRole('region', { name: 'Connect your Plex server' })
		.getByRole('listitem', { name: 'Demo Plex Server' });
	await expect(server).toContainText('Owner');
	await server.getByRole('button', { name: 'Connect' }).click();
	await expect(page.getByRole('region', { name: 'Sync your movies' })).toContainText(
		'20 movies in Movies.'
	);
	await expect(page.getByText('3 of 3 steps done')).toBeVisible();
	await expect(page.getByRole('heading', { name: "You're all set" })).toBeVisible();

	await page.getByRole('link', { name: /Browse your movies/ }).click();
	const library = page.getByRole('listitem', { name: 'Movies' });
	await expect(library).toContainText('20 movies');
	await expect(library).toContainText('Synced');

	await library.getByRole('link', { name: 'Movies' }).click();
	await page.getByRole('searchbox', { name: 'Search titles' }).fill('sherlock');
	await page.getByRole('button', { name: 'Search' }).click();
	const results = page.getByRole('listitem');
	await expect(results).toHaveCount(1);
	await results.getByRole('link', { name: /Sherlock Jr\./ }).click();
	await expect(page.getByRole('heading', { name: /Sherlock Jr\./ })).toBeVisible();
});

test('a shared user joins through an invitation and sees the server as shared', async ({
	page,
	browser
}) => {
	await page.goto('/signin');
	await signInWithPlex(page, 'Demo Owner');
	// Setup is done, so signing in again goes straight to the libraries.
	await expect(page).toHaveURL(/\/libraries$/);
	await page.getByRole('link', { name: 'Users' }).click();
	await page.getByRole('button', { name: 'Create invitation link' }).click();
	const invitation = (await page.getByTestId('invitation-link').textContent()) ?? '';
	expect(invitation).toContain('/invite#');

	// The friend opens the link in their own browser.
	const friend = await (await browser.newContext()).newPage();
	await friend.goto(invitation);
	await expect(friend.getByRole('heading', { name: 'Accept your invitation' })).toBeVisible();
	await signInWithPlex(friend, 'Demo Friend');
	await expect(friend.getByTestId('signed-in-user')).toHaveText('Demo Friend');
	await expect(friend.getByRole('link', { name: 'Users' })).toHaveCount(0);

	await friend.getByRole('link', { name: 'Servers' }).click();
	await expect(friend.getByRole('listitem', { name: 'Demo Plex Server' })).toContainText(
		'Shared with you'
	);
	await friend.context().close();

	// The owner disables the friend, confirming in a dialog.
	await page.reload();
	const member = page.getByRole('listitem', { name: 'demo-friend' });
	await expect(member).toContainText('Member');
	await member.getByRole('button', { name: 'Disable' }).click();
	await page.getByRole('dialog').getByRole('button', { name: 'Disable user' }).click();
	await expect(member).toContainText('Disabled');
});
