import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
import { demoRefusal } from '#lib/demo.svelte.ts';
import { setSession } from '#lib/session.svelte.ts';
import { toasts } from '../ui/toast.svelte.ts';
import type { HomeLibrary } from '#lib/home/home.ts';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi, type Reply } from '#lib/testing/fetch.ts';
import Home from './Home.svelte';
import { dropdownOptions, pickOption } from '#lib/testing/dropdown.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const now = () => new Date(2026, 10, 26, 20, 0);
const minutesAgo = (m: number) => new Date(now().getTime() - m * 60_000).toISOString();

const movies: HomeLibrary = {
	id: 'l1',
	connectionId: 'c1',
	serverName: 'Basement',
	title: 'Movies',
	mediaType: 'movie',
	enabled: true,
	itemCount: 21,
	syncedAt: minutesAgo(2),
	syncState: 'synced',
	index: { state: 'ready', itemsEmbedded: 21, itemsTotal: 21 },
	lastCategorize: { jobId: 'j0', status: 'succeeded', finishedAt: minutesAgo(5) },
	jobs: [],
	stagedProposals: 1
};
const anime: HomeLibrary = {
	...movies,
	id: 'l2',
	title: 'Anime',
	enabled: false,
	itemCount: 0,
	syncedAt: null,
	syncState: 'never',
	index: { state: 'none', itemsEmbedded: 0, itemsTotal: 0 },
	lastCategorize: undefined,
	stagedProposals: 0
};
const westerns: HomeLibrary = {
	...movies,
	id: 'l3',
	title: 'Westerns',
	itemCount: 9,
	stagedProposals: 2
};
const keaton = {
	id: 'p1',
	libraryId: 'l1',
	runId: 'r1',
	title: 'Buster Keaton Comedies',
	type: 'director',
	target: 'collection',
	state: 'staged',
	editable: true,
	explanation: 'Three Keaton features, none in a collection yet.',
	itemCount: 2,
	items: [
		{ id: 'i1', title: 'Sherlock Jr.', year: 1924 },
		{ id: 'i2', title: 'The General', year: 1926 }
	],
	createdAt: minutesAgo(5),
	updatedAt: minutesAgo(5)
};
const job = (id: string, status: string, done: number, total: number) => ({
	id,
	type: 'proposals.categorize',
	status,
	attempts: 1,
	progressDone: done,
	progressTotal: total
});

function stub(extra: Record<string, Reply | Reply[] | ((r: Request) => Reply)> = {}) {
	return stubApi({
		'GET /api/v1/home': { status: 200, body: { libraries: [movies, anime], stagedProposals: 1 } },
		'GET /api/v1/proposals': {
			status: 200,
			body: { proposals: [{ ...keaton, libraryTitle: 'Movies' }], offset: 0, limit: 6 }
		},
		'GET /api/v1/proposals/p1': { status: 200, body: keaton },
		'GET /api/v1/libraries': { status: 200, body: { libraries: [], syncs: [] } },
		...extra
	});
}

// Renders Home and waits for the load it starts: the proposal cards.
async function show(admin = true) {
	const view = render(Home, { libraries: [movies, anime], name: 'Mike', admin, now });
	await screen.findByRole('article', { name: 'Buster Keaton Comedies' });
	return view;
}

// n staged proposals; the stub answers with at most the limit asked for.
function staged(n: number) {
	const all = Array.from({ length: n }, (_, i) => ({
		...keaton,
		id: `s${i + 1}`,
		title: `Group ${i + 1}`
	}));
	const routes: Record<string, Reply | ((r: Request) => Reply)> = {
		'GET /api/v1/proposals': (r) => {
			const limit = Number(new URL(r.url).searchParams.get('limit'));
			const rows = all.slice(0, limit).map((p) => ({ ...p, libraryTitle: 'Movies' }));
			return { status: 200, body: { proposals: rows, offset: 0, limit } };
		}
	};
	for (const p of all) routes[`GET /api/v1/proposals/${p.id}`] = { status: 200, body: p };
	return routes;
}

beforeEach(() => {
	localStorage.clear();
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => {
	vi.unstubAllGlobals();
	setSession(null);
	demoRefusal.open = false;
	toasts.length = 0;
});

describe('Home', () => {
	it('greets the user and shows each library with its state and actions', async () => {
		stub();
		await show();
		expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(
			'Good evening, Mike. What are we watching?'
		);
		// The illustrated sky stays out of the page's reading order.
		const ask = within(screen.getByRole('region', { name: /What are we watching/ }));
		expect(ask.queryByRole('img')).not.toBeInTheDocument();
		expect(screen.getByText('1 library organized · 1 not organized yet')).toBeInTheDocument();
		const server = within(screen.getByRole('region', { name: 'Basement' }));
		expect(server.getByText('Synced 2 minutes ago')).toBeInTheDocument();
		expect(server.getByRole('button', { name: 'Sync now' })).toBeEnabled();
		const row = within(server.getByRole('article', { name: 'Movies' }));
		expect(row.getByText('21 of 21')).toBeInTheDocument();
		expect(row.getByText('2 minutes ago')).toBeInTheDocument();
		expect(row.getByText('5 minutes ago')).toBeInTheDocument();
		expect(row.getByRole('link', { name: '1 to review' })).toHaveAttribute(
			'href',
			'/review?library=l1'
		);
		expect(row.getByRole('link', { name: 'Chat' })).toHaveAttribute('href', '/chat?library=l1');
		expect(row.getByRole('link', { name: 'Browse Movies' })).toHaveAttribute(
			'href',
			'/libraries/l1'
		);

		// The library that is off is folded away below the table.
		expect(screen.queryByRole('article', { name: 'Anime' })).not.toBeInTheDocument();
		const fold = screen.getByRole('button', { name: /Not organized · 1/ });
		expect(fold).toHaveAttribute('aria-expanded', 'false');
		await fireEvent.click(fold);
		expect(screen.getByRole('switch', { name: 'Organize Anime' })).not.toBeChecked();
	});

	it('shows no posters from the library and asks for no movies', async () => {
		const seen = stub();
		await show();
		expect(screen.queryByRole('heading', { name: 'From your library' })).not.toBeInTheDocument();
		expect(screen.queryByRole('list', { name: 'From your library' })).not.toBeInTheDocument();
		expect(seen.some((r) => /\/libraries\/[^/]+\/items/.test(new URL(r.url).pathname))).toBe(false);
	});

	it.each([
		[8, 6],
		[3, 3]
	])('with %i staged proposals shows %i cards', async (count, cards) => {
		stub(staged(count));
		render(Home, { libraries: [movies, anime], name: 'Mike', admin: true, now });
		const waiting = within(screen.getByRole('region', { name: 'Waiting for you' }));
		await waiting.findByRole('article', { name: 'Group 1' });
		await waitFor(() => expect(waiting.getAllByRole('article')).toHaveLength(cards));
		expect(waiting.queryByRole('article', { name: `Group ${cards + 1}` })).not.toBeInTheDocument();
	});

	it('opens a proposal for review or approves it for later without applying it', async () => {
		const seen = stub({
			'GET /api/v1/proposals': [
				{ status: 200, body: { proposals: [{ ...keaton, libraryTitle: 'Movies' }] } },
				{ status: 200, body: { proposals: [] } }
			],
			'POST /api/v1/proposals/p1/state': { status: 200, body: { ...keaton, state: 'approved' } }
		});
		await show();
		expect(screen.getByText('1 proposal waiting in Movies')).toBeInTheDocument();
		const card = within(await screen.findByRole('article', { name: 'Buster Keaton Comedies' }));
		expect(card.getByText('Movies · Collection · director · 2 movies')).toBeInTheDocument();
		const list = seen.find((r) => new URL(r.url).pathname === '/api/v1/proposals')!;
		expect(new URL(list.url).searchParams.toString()).toBe('state=staged&limit=6');
		expect(card.getByText('Three Keaton features, none in a collection yet.')).toBeInTheDocument();
		expect(card.getByRole('img', { name: 'Sherlock Jr. and The General' })).toBeInTheDocument();
		expect(card.getByRole('link', { name: 'Look closer' })).toHaveAttribute('href', '/review/p1');

		await fireEvent.click(card.getByRole('button', { name: 'Approve for later' }));
		await waitFor(() =>
			expect(seen.some((r) => r.method === 'POST' && r.url.endsWith('/proposals/p1/state'))).toBe(
				true
			)
		);
		const post = seen.find((r) => r.method === 'POST')!;
		expect(await post.json()).toEqual({ state: 'approved' });
		await waitFor(() =>
			expect(toasts[0]?.message).toBe(
				'“Buster Keaton Comedies” approved for later. Nothing changed in Plex.'
			)
		);
		await waitFor(() =>
			expect(screen.queryByRole('article', { name: keaton.title })).not.toBeInTheDocument()
		);
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1);
	});

	it('starts auto-categorize from a library’s menu, not from the Waiting header', async () => {
		const seen = stub({
			'POST /api/v1/libraries/l1/categorize': {
				status: 202,
				body: { job: job('j1', 'queued', 0, 0), started: true }
			}
		});
		await show();
		expect(screen.queryByRole('button', { name: 'Look for more groups' })).not.toBeInTheDocument();
		const row = within(screen.getByRole('article', { name: 'Movies' }));
		await fireEvent.click(row.getByRole('button', { name: 'More for Movies' }));
		await fireEvent.click(row.getByRole('button', { name: 'Auto-categorize' }));
		await waitFor(() =>
			expect(
				seen.some((r) => r.method === 'POST' && r.url.endsWith('/libraries/l1/categorize'))
			).toBe(true)
		);
	});

	it('shows a categorization of one library on its own row only', async () => {
		const running: HomeLibrary = {
			...movies,
			jobs: [{ ...job('j1', 'running', 1, 8), status: 'running' }]
		};
		stub({
			'GET /api/v1/home': { status: 200, body: { libraries: [running, westerns] } }
		});
		render(Home, { libraries: [running, westerns], name: 'Mike', admin: true, now });
		const row = within(screen.getByRole('article', { name: 'Movies' }));
		expect(await row.findByText('Auto-categorizing · 1 of 8')).toBeInTheDocument();
		await fireEvent.click(row.getByRole('button', { name: 'More for Movies' }));
		expect(row.getByRole('button', { name: 'Auto-categorize' })).toBeDisabled();

		const other = within(screen.getByRole('article', { name: 'Westerns' }));
		expect(other.queryByRole('status')).not.toBeInTheDocument();
		await fireEvent.click(other.getByRole('button', { name: 'More for Westerns' }));
		expect(other.getByRole('button', { name: 'Auto-categorize' })).toBeEnabled();
	});

	it('says when a sync started the last categorization', async () => {
		const afterSync = {
			...westerns,
			lastCategorize: { ...movies.lastCategorize!, trigger: 'schedule' as const }
		};
		const byHand = {
			...movies,
			lastCategorize: { ...movies.lastCategorize!, trigger: 'manual' as const }
		};
		stub({
			'GET /api/v1/home': { status: 200, body: { libraries: [byHand, afterSync] } }
		});
		render(Home, { libraries: [byHand, afterSync], name: 'Mike', admin: true, now });
		const synced = within(screen.getByRole('article', { name: 'Westerns' }));
		expect(await synced.findByText('after sync')).toBeInTheDocument();
		const clicked = within(screen.getByRole('article', { name: 'Movies' }));
		expect(clicked.queryByText('after sync')).not.toBeInTheDocument();
	});

	it('hides admin actions from a member', async () => {
		stub();
		await show(false);
		expect(screen.queryByRole('button', { name: 'Look for more groups' })).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'More for Movies' })).not.toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: /Not organized · 1/ }));
		expect(screen.queryByRole('switch')).not.toBeInTheDocument();
		expect(screen.getByText('an admin can turn these on in Settings')).toBeInTheDocument();
	});

	it('syncs a server and turns a library on', async () => {
		const seen = stub({
			'POST /api/v1/connections/c1/sync': {
				status: 202,
				body: { job: { ...job('j2', 'queued', 0, 0), type: 'plex.sync' }, started: true }
			},
			'PUT /api/v1/admin/libraries/l2': { status: 200, body: { ...anime, enabled: true } }
		});
		await show();
		await fireEvent.click(screen.getByRole('button', { name: 'Sync now' }));
		await fireEvent.click(screen.getByRole('button', { name: /Not organized · 1/ }));
		await fireEvent.click(screen.getByRole('switch', { name: 'Organize Anime' }));
		await waitFor(() => {
			expect(seen.some((r) => r.url.endsWith('/connections/c1/sync'))).toBe(true);
			expect(seen.some((r) => r.method === 'PUT' && r.url.endsWith('/admin/libraries/l2'))).toBe(
				true
			);
		});
		const put = seen.find((r) => r.method === 'PUT')!;
		expect(await put.json()).toEqual({ enabled: true });
	});

	it('follows a running job live and reloads when one starts or ends', async () => {
		let homes = 0;
		const running = { ...movies, jobs: [job('j1', 'running', 1, 8)] };
		stub({
			'GET /api/v1/home': () => {
				homes++;
				return { status: 200, body: { libraries: [homes > 1 ? movies : running, anime] } };
			}
		});
		await show();
		const stream = FakeEventSource.last!;
		stream.send('job', job('j1', 'running', 1, 8));
		const card = within(screen.getByRole('article', { name: 'Movies' }));
		expect(await card.findByText('Auto-categorizing · 1 of 8')).toBeInTheDocument();

		stream.send('job', job('j1', 'running', 3, 8));
		expect(await card.findByText('Auto-categorizing · 3 of 8')).toBeInTheDocument();
		expect(card.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '3');
		expect(homes).toBe(1);

		stream.send('job', job('j1', 'succeeded', 8, 8));
		await waitFor(() => expect(card.queryByRole('status')).not.toBeInTheDocument());
		expect(homes).toBe(2);
	});

	it('shows a proposal an agent stages, with its library’s waiting count', async () => {
		const empty = { ...movies, stagedProposals: 0 };
		let staged = false;
		let homes = 0;
		stub({
			'GET /api/v1/home': () => {
				homes++;
				return { status: 200, body: { libraries: [staged ? movies : empty] } };
			},
			'GET /api/v1/proposals': () => ({
				status: 200,
				body: {
					proposals: staged ? [{ ...keaton, libraryTitle: 'Movies' }] : [],
					offset: 0,
					limit: 6
				}
			})
		});
		render(Home, { libraries: [empty], name: 'Mike', admin: true, now });
		const waiting = within(screen.getByRole('region', { name: 'Waiting for you' }));
		expect(waiting.getByText('Nothing waiting in Movies')).toBeInTheDocument();

		// Connecting reloads the summary on its own, so connect before the agent stages.
		await FakeEventSource.connect();
		await waitFor(() => expect(homes).toBe(1));
		staged = true;
		FakeEventSource.last!.send('staged', { proposalId: 'p1', libraryId: 'l1' });
		expect(await waiting.findByRole('article', { name: 'Buster Keaton Comedies' })).toBeVisible();
		expect(await waiting.findByText('1 proposal waiting in Movies')).toBeInTheDocument();
	});

	it('shows one bar for a server’s sync and moves it for every library', async () => {
		const sync = { ...job('j9', 'running', 3, 30), status: 'running' as const, type: 'plex.sync' };
		const both = [
			{ ...movies, jobs: [sync] },
			{ ...westerns, jobs: [sync] }
		];
		stub({ 'GET /api/v1/home': { status: 200, body: { libraries: both } } });
		render(Home, { libraries: both, name: 'Mike', admin: true, now });
		const bar = await screen.findByRole('status', { name: 'Sync of Basement' });
		expect(bar).toHaveTextContent('Syncing · 3 of 30');
		expect(screen.getAllByRole('status')).toHaveLength(1);
		expect(screen.getByRole('button', { name: 'Sync now' })).toBeDisabled();

		FakeEventSource.last!.send('job', { ...sync, progressDone: 12 });
		await waitFor(() => expect(bar).toHaveTextContent('Syncing · 12 of 30'));
	});

	it('groups libraries under each server and names their server', async () => {
		const cabin = {
			...westerns,
			id: 'l4',
			title: 'Movies',
			connectionId: 'c2',
			serverName: 'Cabin'
		};
		stub({ 'GET /api/v1/home': { status: 200, body: { libraries: [movies, cabin] } } });
		render(Home, { libraries: [movies, cabin], name: 'Mike', admin: true, now });
		const basement = within(await screen.findByRole('region', { name: 'Basement' }));
		expect(basement.getByRole('article', { name: 'Movies · Basement' })).toBeInTheDocument();
		const other = within(screen.getByRole('region', { name: 'Cabin' }));
		expect(other.getByRole('article', { name: 'Movies · Cabin' })).toBeInTheDocument();
		expect(screen.getByText('2 libraries organized on 2 servers')).toBeInTheDocument();
	});

	it('names the destination when a proposal adds to an existing collection', async () => {
		stub({
			'GET /api/v1/proposals/p1': {
				status: 200,
				body: { ...keaton, outputId: 'o1', outputTitle: 'Silent movie' }
			}
		});
		await show();
		expect(screen.getByText('Adds to Silent movie')).toBeVisible();
	});

	it('leaves an unsupported demo question editable without creating an empty chat', async () => {
		setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok', {
			resetsAt: minutesAgo(0),
			prompts: ['Christmas movies']
		});
		const seen = stub();
		const view = await show();
		const box = screen.getByRole('textbox', { name: 'Ask about Movies' });
		await fireEvent.input(box, { target: { value: 'Heist movies' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
		expect(demoRefusal.open).toBe(true);
		expect(box).toHaveValue('Heist movies');
		expect(seen.some((r) => r.method === 'POST')).toBe(false);
		view.unmount();
	});

	it('asks a question in a new chat in its only library', async () => {
		const seen = stub({
			'POST /api/v1/libraries/l1/conversations': {
				status: 201,
				body: { id: 'c9', libraryId: 'l1', title: '', createdAt: '', updatedAt: '' }
			},
			'POST /api/v1/conversations/c9/messages': {
				status: 202,
				body: { message: { id: 'm1' } }
			}
		});
		await show();
		expect(screen.queryByRole('combobox', { name: 'Ask about' })).not.toBeInTheDocument();
		const box = screen.getByRole('textbox', { name: 'Ask about Movies' });
		await fireEvent.click(screen.getByRole('button', { name: 'Something silent and funny' }));
		expect(box).toHaveValue('Something silent and funny');
		expect(box).toHaveFocus();
		await fireEvent.input(box, { target: { value: 'Heist movies' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/chat/c9'));
		const message = seen.find((r) => r.url.endsWith('/conversations/c9/messages'))!;
		expect(await message.json()).toEqual({ text: 'Heist movies' });
	});

	it('asks about a TV library as well as movie libraries', async () => {
		const tv: HomeLibrary = { ...westerns, id: 'l4', title: 'TV Shows', mediaType: 'show' };
		stub({ 'GET /api/v1/home': { status: 200, body: { libraries: [movies, tv] } } });
		render(Home, { libraries: [movies, tv], name: 'Mike', admin: true, now });
		await screen.findByRole('article', { name: 'Buster Keaton Comedies' });
		const picker = screen.getByRole('combobox', { name: 'Ask about' });
		expect(await dropdownOptions(picker)).toEqual(['Movies', 'TV Shows']);
		await pickOption(picker, 'TV Shows');
		await fireEvent.click(screen.getByRole('button', { name: 'A show for tonight' }));
		expect(screen.getByRole('textbox', { name: 'Ask about TV Shows' })).toHaveValue(
			'A show for tonight'
		);
		expect(screen.queryByText('Films under 90 minutes')).not.toBeInTheDocument();
	});

	it('picks the library to ask about in the box and remembers it', async () => {
		localStorage.setItem('mithrandir.library', 'l3');
		const seen = stub({
			'GET /api/v1/home': { status: 200, body: { libraries: [movies, anime, westerns] } },
			'POST /api/v1/libraries/l1/conversations': {
				status: 201,
				body: { id: 'c9', libraryId: 'l1', title: '', createdAt: '', updatedAt: '' }
			},
			'POST /api/v1/conversations/c9/messages': { status: 202, body: { message: { id: 'm1' } } }
		});
		render(Home, { libraries: [movies, anime, westerns], name: 'Mike', admin: true, now });
		const picker = screen.getByRole('combobox', { name: 'Ask about' });
		expect(picker).toHaveTextContent('Westerns');
		expect(await dropdownOptions(picker)).toEqual(['Movies', 'Westerns']);
		expect(screen.getByRole('textbox', { name: 'Ask about Westerns' })).toBeInTheDocument();

		await pickOption(picker, 'Movies');
		expect(localStorage.getItem('mithrandir.library')).toBe('l1');
		await fireEvent.click(screen.getByRole('button', { name: 'A thriller for tonight' }));
		const box = screen.getByRole('textbox', { name: 'Ask about Movies' });
		expect(box).toHaveValue('A thriller for tonight');
		await fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/chat/c9'));
		expect(seen.some((r) => r.url.endsWith('/libraries/l3/conversations'))).toBe(false);
	});

	it('shows what waits across libraries', async () => {
		const tumbleweeds = {
			...keaton,
			id: 'p2',
			libraryId: 'l3',
			title: 'Dusty Trails',
			target: 'playlist',
			type: 'mood'
		};
		stub({
			'GET /api/v1/home': { status: 200, body: { libraries: [movies, anime, westerns] } },
			'GET /api/v1/proposals': {
				status: 200,
				body: {
					proposals: [
						{ ...tumbleweeds, libraryTitle: 'Westerns' },
						{ ...keaton, libraryTitle: 'Movies' }
					],
					offset: 0,
					limit: 6
				}
			},
			'GET /api/v1/proposals/p2': { status: 200, body: tumbleweeds }
		});
		render(Home, { libraries: [movies, anime, westerns], name: 'Mike', admin: true, now });
		const waiting = within(screen.getByRole('region', { name: 'Waiting for you' }));
		expect(waiting.getByText('3 proposals waiting across 2 libraries')).toBeInTheDocument();
		const trails = within(await waiting.findByRole('article', { name: 'Dusty Trails' }));
		expect(trails.getByText('Westerns · Playlist · mood · 2 movies')).toBeInTheDocument();
		const keatons = within(waiting.getByRole('article', { name: 'Buster Keaton Comedies' }));
		expect(keatons.getByText('Movies · Collection · director · 2 movies')).toBeInTheDocument();
	});
});
