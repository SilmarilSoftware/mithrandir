import { tvServerLog } from '../playwright.config';
import { expect, test } from './fixtures';
import { ownerServerToken, plexCollections, plexPlaylists, signInWithPlex } from './demo';

// TV libraries are read show by show, never episode by episode, and do all
// a film library does. On its own fresh demo server, whose TV Shows library
// holds three Star Trek series, three HBO dramas and four more shows. The
// demo model keeps the Star Trek series and the HBO network, and drafts a
// playlist of crime dramas in chat.

test('the owner organises a TV library: browses its shows, gets suggestions, adds a collection of shows to Plex and a playlist from chat', async ({
	page,
	request
}) => {
	await page.goto('/');
	await signInWithPlex(page, 'Demo Owner');
	await expect(page.getByRole('heading', { name: 'Welcome, Demo Owner' })).toBeVisible();
	const connect = page.getByRole('region', { name: 'Connect your Plex server' });
	await connect
		.getByRole('listitem', { name: 'Demo Plex Server' })
		.getByRole('button', { name: 'Connect' })
		.click();
	await connect.getByRole('button', { name: 'Continue', exact: true }).click();

	// The TV library starts off like the film ones; the owner organises it alone.
	const pick = page.getByRole('region', { name: 'Pick the libraries to organize' });
	const tv = pick.getByRole('switch', { name: 'Organize TV Shows' });
	await expect(tv).toHaveAttribute('aria-checked', 'false');
	await tv.click();
	await pick.getByRole('button', { name: 'Continue with 1 library' }).click();
	await expect(pick).toContainText('Organizing TV Shows.');

	// A TV library is indexed for chat like a film one; the owner asks for
	// suggestions in First look.
	await page
		.getByRole('region', { name: 'Choose an AI model' })
		.getByRole('button', { name: 'Continue', exact: true })
		.click();
	// The TV library has nothing made in Plex to adopt.
	const adopt = page.getByRole('region', { name: 'Your collections and playlists in Plex' });
	await expect(adopt).toContainText('You have no collections or playlists in Plex to adopt.');
	await adopt.getByRole('button', { name: 'Continue', exact: true }).click();
	const look = page.getByRole('region', { name: 'First look' });
	await expect(page.getByText('4 of 4 steps done')).toBeVisible();
	await expect(look.getByRole('status', { name: 'TV Shows status' })).toHaveText(
		'10 shows · ready for chat'
	);
	await look.getByRole('checkbox', { name: 'Suggest collections for TV Shows' }).check();
	await look.getByRole('button', { name: 'Suggest collections and continue' }).click();
	const lookHeader = look.getByRole('button', { name: /First look/ });
	await expect(lookHeader).toHaveAttribute('aria-expanded', 'false');
	await expect(lookHeader).toContainText('10 shows in TV Shows.');
	await lookHeader.click();
	await expect(look.getByRole('status', { name: 'TV Shows status' })).toHaveText(
		'10 shows · 2 proposals waiting in Review'
	);

	// Home counts shows and offers chat in the TV library.
	await page.goto('/');
	const row = page.getByRole('article', { name: 'TV Shows' });
	await expect(row).toContainText('10 shows');
	await expect(row).toContainText('10 of 10');
	await expect(row.getByRole('link', { name: 'Chat' })).toBeVisible();

	// Browsing lists shows with their seasons; a show's page has its seasons
	// and episodes, and chat about the show.
	await row.getByRole('link', { name: 'Browse TV Shows' }).click();
	await expect(page.getByText('10 shows · Demo Plex Server')).toBeVisible();
	const shows = page.getByRole('list', { name: 'Shows' }).getByRole('listitem');
	await expect(shows).toHaveCount(10);
	const tng = shows.filter({ hasText: 'Star Trek: The Next Generation' });
	await expect(tng).toContainText('1987 · 7 seasons');
	await tng.getByRole('link').click();
	await expect(page.getByRole('heading', { name: 'Star Trek: The Next Generation' })).toBeVisible();
	await expect(page.getByText('1987 · 7 seasons · 178 episodes')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Chat about this show' })).toBeVisible();

	// Review speaks of shows, and calls the studio group a network.
	await page
		.getByRole('navigation', { name: 'Main' })
		.getByRole('link', { name: /^Review/ })
		.click();
	const queue = page.getByRole('list', { name: 'Proposals' }).getByRole('listitem');
	await expect(queue).toHaveCount(2);
	await queue.getByRole('link', { name: 'HBO' }).click();
	await expect(page.getByText(/New collection · by network/)).toBeVisible();
	await queue.getByRole('link', { name: 'Star Trek' }).click();
	await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Star Trek');
	await expect(page.getByRole('heading', { name: '3 shows' })).toBeVisible();

	// Adding it makes a collection of shows in the TV section of Plex.
	await page.getByRole('button', { name: 'Add to Plex' }).click();
	await page
		.getByRole('dialog', { name: 'Add to Plex?' })
		.getByRole('button', { name: 'Add it' })
		.click();
	await expect(page.getByText('This collection is in Plex.')).toBeVisible();
	expect(await plexCollections(request, tvServerLog, '3')).toEqual([
		{
			title: 'Star Trek',
			items: ['Star Trek: The Next Generation', 'Star Trek: Deep Space Nine', 'Star Trek: Voyager']
		}
	]);

	// Its collection page counts shows.
	await page
		.getByRole('navigation', { name: 'Main' })
		.getByRole('link', { name: 'Collections' })
		.click();
	await expect(
		page.getByRole('list', { name: 'Collections and playlists' }).getByRole('link', {
			name: 'Star Trek'
		})
	).toHaveAccessibleDescription('Collection · 3 shows');

	// Chat in the TV library speaks of shows, and a playlist of shows plays
	// every episode of each in Plex.
	await page.goto('/');
	await page.getByRole('article', { name: 'TV Shows' }).getByRole('link', { name: 'Chat' }).click();
	// The collection just added to this library can start a question about shows.
	await page
		.getByRole('region', { name: 'From your library' })
		.getByRole('button', { name: 'Explore Star Trek', exact: true })
		.click();
	const message = page.getByRole('textbox', { name: 'Message' });
	await expect(message).toHaveValue('Which shows would fit in @Star Trek?');
	await message.fill('Make me a playlist of crime dramas');
	await page.getByRole('button', { name: 'Send' }).click();
	const answer = page
		.getByRole('list', { name: 'Messages' })
		.getByRole('listitem', { name: 'Mithrandir' });
	await expect(answer).toContainText('Looked through TV Shows for crime shows · 3 shows', {
		timeout: 15_000
	});
	await expect(answer).toContainText('I drafted Crime Night with three crime dramas.');
	const draft = answer.getByRole('article', { name: 'Draft: Crime Night' });
	await expect(draft).toContainText('Three crime dramas to binge. 3 shows.');
	await draft.getByRole('button', { name: 'Send to review' }).click();
	await draft.getByRole('link', { name: 'Open in Review' }).click();
	await expect(page.getByRole('textbox', { name: 'Title' })).toHaveValue('Crime Night');
	await page.getByRole('button', { name: 'Add to Plex' }).click();
	const confirm = page.getByRole('dialog', { name: 'Add to Plex?' });
	await expect(confirm).toContainText('your playlist “Crime Night” with 3 shows');
	await confirm.getByRole('button', { name: 'Add it' }).click();
	await expect(page.getByText('This playlist is in Plex.')).toBeVisible();
	// Breaking Bad, The Sopranos and The Wire: 62 + 86 + 60 episodes.
	const playlists = await plexPlaylists(request, tvServerLog, ownerServerToken);
	expect(playlists.find((p) => p.title === 'Crime Night')?.items).toHaveLength(208);
});
