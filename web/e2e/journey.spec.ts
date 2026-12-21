import { expect, test } from './fixtures';
import { phoneServerLog } from '../playwright.config';
import { fitsTheScreen, plexCollections, signInWithPlex } from './demo';

// The whole journey on a 390px-wide phone, against its own fresh demo server:
// first-time setup with the library pick, Home, a chat that drafts a
// collection, Send to review, Add to Plex, Activity and Settings, then an
// agent's token and its proposal over MCP. Every page it lands on fits the
// screen.

test('a new owner sets up, asks for a collection and adds it to Plex, all on a phone', async ({
	page,
	request
}) => {
	const tabs = page.getByRole('navigation', { name: 'Tabs' });

	// Setup: connect the server, then pick Movies in the library step. No
	// step moves on by itself; each waits for Continue.
	await page.goto('/');
	await expect(page.getByRole('heading', { name: 'Set up Mithrandir' })).toBeVisible();
	await fitsTheScreen(page);
	await signInWithPlex(page, 'Demo Owner');
	await expect(page.getByRole('heading', { name: 'Welcome, Demo Owner' })).toBeVisible();
	const connect = page.getByRole('region', { name: 'Connect your Plex server' });
	await connect
		.getByRole('listitem', { name: 'Demo Plex Server' })
		.getByRole('button', { name: 'Connect', exact: true })
		.click();
	await connect.getByRole('button', { name: 'Continue', exact: true }).click();
	const pick = page.getByRole('region', { name: 'Pick the libraries to organize' });
	await pick.getByRole('switch', { name: 'Organize Movies' }).click();
	await fitsTheScreen(page);
	await pick.getByRole('button', { name: 'Continue with 1 library' }).click();
	await expect(pick).toContainText('Organizing Movies.');
	// Demo mode comes with its models set; the step still waits for Continue.
	const models = page.getByRole('region', { name: 'Choose an AI model' });
	await models.getByRole('button', { name: 'Continue', exact: true }).click();
	// What was made in Plex comes before First look; the owner skips it.
	const adopt = page.getByRole('region', { name: 'Your collections and playlists in Plex' });
	await expect(adopt.getByRole('button', { name: /Your collections/ })).toHaveAttribute(
		'aria-expanded',
		'true'
	);
	await adopt.getByRole('button', { name: 'Skip', exact: true }).click();
	await expect(
		page.getByRole('region', { name: 'First look' }).getByRole('button', { name: /First look/ })
	).toHaveAttribute('aria-expanded', 'true');
	await expect(page.getByText('4 of 4 steps done')).toBeVisible();
	// First look is done without categorizing; the owner ticks Movies for
	// suggestions, and the one button starts them and moves on.
	const look = page.getByRole('region', { name: 'First look' });
	await expect(look.getByText('No suggestions for now.')).toBeVisible();
	await fitsTheScreen(page);
	await look.getByRole('checkbox', { name: 'Suggest collections for Movies' }).check();
	await look.getByRole('button', { name: 'Suggest collections and continue' }).click();
	// The button closes the step once the run has started; open it again only
	// then, or the click closes it first.
	const lookHeader = look.getByRole('button', { name: /First look/ });
	await expect(lookHeader).toHaveAttribute('aria-expanded', 'false');
	await lookHeader.click();
	await expect(look.getByRole('status', { name: 'Movies status' })).toHaveText(
		'38 movies · 2 proposals waiting in Review'
	);
	await pick.getByRole('button', { name: /Pick the libraries/ }).click();
	await expect(pick.getByRole('switch', { name: 'Organize Movies' })).toHaveAttribute(
		'aria-checked',
		'true'
	);
	await fitsTheScreen(page);

	// Home: the places are tabs at the bottom, the library card says it is
	// ready, and the ask box starts a chat.
	await tabs.getByRole('link', { name: 'Home' }).click();
	await expect(page.getByRole('heading', { name: /What are we watching\?/ })).toBeVisible();
	await expect(page.getByRole('navigation', { name: 'Main' })).toBeHidden();
	await expect(page.getByRole('article', { name: 'Movies' })).toContainText('38 of 38');
	await fitsTheScreen(page);
	await page
		.getByRole('textbox', { name: 'Ask about Movies' })
		.fill('Find me some Christmas movies');
	await page.getByRole('button', { name: 'Ask', exact: true }).click();

	// Chat: the answer drafts a collection; the conversation list is a drawer.
	await expect(page).toHaveURL(/\/chat\/[^/?]+$/);
	const draft = page
		.getByRole('list', { name: 'Messages' })
		.getByRole('article', { name: 'Draft: Christmas Classics' });
	await expect(draft.getByRole('list', { name: 'Items' }).getByRole('listitem')).toHaveCount(7);
	await expect(page.getByRole('textbox', { name: 'Message' })).toBeInViewport();
	await fitsTheScreen(page);
	// The gauge under the chat box opens what the next message sends.
	await page.getByRole('button', { name: /^Context \d+% full$/ }).click();
	const usage = page.getByRole('dialog', { name: 'Context' });
	await expect(
		usage.getByRole('list', { name: 'How it is used' }).getByRole('listitem')
	).toHaveCount(5);
	await fitsTheScreen(page);
	await page.keyboard.press('Escape');
	await expect(usage).toBeHidden();
	// Picking a follow-up puts it in the phone composer without sending a second message.
	await page
		.getByRole('group', { name: 'Follow-up questions' })
		.getByRole('button', { name: 'Find similar movies' })
		.click();
	const reply = page.getByRole('textbox', { name: 'Message' });
	await expect(reply).toBeFocused();
	await expect(reply).toHaveValue('Find more movies like these in my library.');
	await expect(page.getByRole('listitem', { name: 'You', exact: true })).toHaveCount(1);
	await fitsTheScreen(page);
	await reply.clear();
	await page.getByRole('button', { name: 'Conversations' }).click();
	const drawer = page.getByRole('dialog', { name: 'Conversations' });
	await expect(drawer.getByRole('link', { name: 'Christmas movies', exact: true })).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(drawer).toBeHidden();

	// Send to review, then add it to Plex from the review page.
	await draft.getByRole('button', { name: 'Send to review' }).click();
	await draft.getByRole('link', { name: 'Open in Review' }).click();
	await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Christmas Classics');
	await expect(page.getByText('Nothing changes in Plex until you add it.')).toBeVisible();
	// The page can fit even while the description scrolls inside its field.
	const description = page.getByRole('textbox', { name: 'Description' });
	expect(
		await description.evaluate(
			(el) => el.scrollWidth <= el.clientWidth && el.scrollHeight <= el.clientHeight
		)
	).toBe(true);
	const actionTop = (name: string) =>
		page
			.getByRole('button', { name, exact: true })
			.evaluate((el) => el.getBoundingClientRect().top);
	expect(await actionTop('Reject')).toBe(await actionTop('Add to Plex'));
	await fitsTheScreen(page);
	await page.getByRole('button', { name: 'Add to Plex' }).click();
	await page
		.getByRole('dialog', { name: 'Add to Plex?' })
		.getByRole('button', { name: 'Add it' })
		.click();
	await expect(page.getByText('This collection is in Plex.')).toBeVisible();
	const added = (await plexCollections(request, phoneServerLog)).find(
		(c) => c.title === 'Christmas Classics'
	);
	expect(added?.items).toHaveLength(7);

	// The review queue, the Collections tab and the library fit too.
	await tabs.getByRole('link', { name: /^Review/ }).click();
	await expect(page.getByRole('list', { name: 'Proposals' })).toBeVisible();
	await fitsTheScreen(page);
	await tabs.getByRole('link', { name: 'Collections' }).click();
	await expect(
		page
			.getByRole('list', { name: 'Collections and playlists' })
			.getByRole('link', { name: 'Christmas Classics' })
	).toBeVisible();
	await fitsTheScreen(page);
	const search = page.getByRole('searchbox', { name: 'Search titles' });
	await search.fill('christmas');
	await page.getByRole('button', { name: 'List view' }).click();
	const table = page.getByRole('table', { name: 'Collections and playlists' });
	await expect(table.getByRole('link', { name: 'Christmas Classics' })).toBeVisible();
	await expect(search).toHaveValue('christmas');
	await fitsTheScreen(page);
	await page.getByRole('button', { name: 'Grid view' }).click();
	await expect(search).toHaveValue('christmas');
	await search.clear();
	await page.getByRole('button', { name: 'Playlists' }).click();
	await expect(page.getByRole('link', { name: 'Ask for a playlist' })).toHaveCount(0);

	// A bookmarked Chat prompt still opens with its editable text.
	await page.goto('/chat?prompt=Make+a+playlist+of+');
	await expect(page.getByRole('textbox', { name: 'Message' })).toHaveValue('Make a playlist of ');
	await page.goBack();
	await page.getByRole('button', { name: 'Browse media' }).click();
	const movies = page.getByRole('link', { name: 'Movies', exact: true });
	await expect(movies).toBeVisible();
	await fitsTheScreen(page);
	await movies.click();
	const grid = page.getByRole('list', { name: 'Movies' }).getByRole('listitem');
	await expect(grid).toHaveCount(38);
	await fitsTheScreen(page);
	await page.getByRole('link', { name: 'Not in a collection' }).click();
	await page.getByRole('button', { name: 'Filters (1)' }).click();
	await page.getByRole('combobox', { name: 'Decade' }).click();
	await page.getByRole('option', { name: '1990s' }).click();
	await fitsTheScreen(page);
	await page.getByRole('link', { name: 'Apply filters' }).click();
	await expect(page.getByRole('button', { name: 'Filters (2)' })).toBeInViewport();
	await expect(page).toHaveURL(/decade=1990&collection=none/);
	await fitsTheScreen(page);
	await page.getByRole('link', { name: 'Clear filters' }).click();
	await expect(grid).toHaveCount(38);
	await grid.getByRole('link', { name: /^Elf\b/ }).click();
	await expect(page.getByRole('article', { name: 'Elf' })).toContainText('Jon Favreau');
	await fitsTheScreen(page);

	// Activity, from the account menu: the collection just added to Plex.
	await page.getByRole('button', { name: 'Account' }).click();
	await page.getByRole('link', { name: 'Activity' }).click();
	const today = page.getByRole('region', { name: 'Today' });
	await expect(today).toContainText('Added the collection Christmas Classics to Plex');
	await expect(today.getByRole('link', { name: 'Christmas Classics' })).toBeVisible();
	await fitsTheScreen(page);

	// Settings: from the account menu, every page in its menu fits.
	await page.getByRole('button', { name: 'Account' }).click();
	await page.getByRole('link', { name: 'Settings' }).click();
	const menu = page.getByRole('navigation', { name: 'Settings' });
	for (const name of [
		'Plex servers',
		'Libraries',
		'AI models',
		'People',
		'Usage',
		'Monitoring',
		'Debug',
		'Agents',
		'About'
	]) {
		await menu.getByRole('link', { name }).click();
		await expect(page.getByRole('heading', { name, exact: true })).toBeVisible();
		await fitsTheScreen(page);
	}

	// Agents: a token made here lets an agent such as Claude Code read the
	// library over MCP and send a proposal to Review, named for the token.
	// Removing the token cuts the agent off.
	await menu.getByRole('link', { name: 'Agents' }).click();
	await page.getByLabel('Name').fill('Claude Code');
	await page.getByRole('button', { name: 'Make token' }).click();
	const token = (await page.getByLabel('Token', { exact: true }).textContent())?.trim() ?? '';
	expect(token).toMatch(/^mth_/);
	await fitsTheScreen(page);
	const mcp = (method: string, params: unknown) =>
		request.post('/mcp', {
			headers: { Authorization: `Bearer ${token}`, Accept: 'application/json, text/event-stream' },
			data: { jsonrpc: '2.0', id: 1, method, params }
		});
	const call = async (name: string, args: Record<string, unknown>) => {
		const res = await mcp('tools/call', { name, arguments: args });
		expect(res.status()).toBe(200);
		const { result } = await res.json();
		expect(result.isError ?? false, result.content[0].text).toBe(false);
		return JSON.parse(result.content[0].text);
	};
	const { libraries } = await call('list_libraries', {});
	const library = libraries.find((l: { title: string }) => l.title === 'Movies').id;
	await call('filter_library', { library, limit: 2 });
	const staged = await call('propose', {
		library,
		title: 'Agent Picks',
		type: 'genre',
		items: [1, 2],
		target: 'playlist'
	});
	expect(staged.staged).toBe(true);
	await tabs.getByRole('link', { name: /^Review/ }).click();
	await expect(page.getByRole('listitem', { name: 'Agent Picks' })).toContainText(
		'Claude Code · 2 movies'
	);
	await page.getByRole('button', { name: 'Account' }).click();
	await page.getByRole('link', { name: 'Settings' }).click();
	await menu.getByRole('link', { name: 'Agents' }).click();
	await page.getByRole('button', { name: 'Remove Claude Code' }).click();
	await expect(page.getByText(/No tokens yet/)).toBeVisible();
	expect((await mcp('tools/list', {})).status()).toBe(401);
});
