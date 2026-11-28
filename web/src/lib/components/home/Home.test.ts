import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
import type { HomeLibrary } from '$lib/home/home';
import { nav } from '$lib/shell/nav.svelte';
import { FakeEventSource } from '$lib/testing/eventsource';
import { stubApi, type Reply } from '$lib/testing/fetch';
import Home from './Home.svelte';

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
const film = (id: string, title: string) => ({ id, title, year: 1927, directors: ['Fritz Lang'] });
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
			body: { proposals: [{ ...keaton, libraryTitle: 'Movies' }], offset: 0, limit: 4 }
		},
		'GET /api/v1/proposals/p1': { status: 200, body: keaton },
		'GET /api/v1/libraries/l1/items': {
			status: 200,
			body: { items: [film('i3', 'Metropolis'), film('i4', 'Sunrise')], total: 21 }
		},
		'GET /api/v1/libraries': { status: 200, body: { libraries: [], syncs: [] } },
		...extra
	});
}

// Renders Home and waits for the loads it starts: the proposal cards and the
// poster row.
async function show(admin = true) {
	const view = render(Home, { libraries: [movies, anime], name: 'Mike', admin, now });
	await screen.findByRole('article', { name: 'Buster Keaton Comedies' });
	await screen.findByRole('list', { name: 'From your library' });
	return view;
}

beforeEach(() => {
	nav.libraryId = '';
	localStorage.clear();
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => vi.unstubAllGlobals());

describe('Home', () => {
	it('greets the user and shows each library with its state and actions', async () => {
		stub();
		await show();
		expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(
			'Good evening, Mike. What are we watching?'
		);
		const card = within(screen.getByRole('article', { name: 'Movies' }));
		expect(card.getByText('Basement · 21 films')).toBeInTheDocument();
		expect(card.getByText('All good')).toBeInTheDocument();
		expect(card.getByText('21 of 21')).toBeInTheDocument();
		expect(card.getByText('2 minutes ago')).toBeInTheDocument();
		expect(card.getByText('5 minutes ago')).toBeInTheDocument();
		expect(card.getByRole('link', { name: 'Ask about it' })).toHaveAttribute(
			'href',
			'/chat?library=l1'
		);
		expect(card.getByRole('link', { name: 'Browse' })).toHaveAttribute('href', '/libraries/l1');

		const off = within(screen.getByRole('article', { name: 'Anime' }));
		expect(off.getByText('Not organised yet')).toBeInTheDocument();
		expect(off.queryByRole('button', { name: 'Sync now' })).not.toBeInTheDocument();

		const shelf = within(await screen.findByRole('list', { name: 'From your library' }));
		expect(shelf.getByRole('link', { name: /Metropolis/ })).toHaveAttribute(
			'href',
			'/libraries/l1/items/i3'
		);
	});

	it('shows staged proposals; Approve approves one and Look closer opens it', async () => {
		const seen = stub({
			'POST /api/v1/proposals/p1/state': { status: 200, body: { ...keaton, state: 'approved' } }
		});
		await show();
		expect(screen.getByText('1 proposal waiting in Movies')).toBeInTheDocument();
		const card = within(await screen.findByRole('article', { name: 'Buster Keaton Comedies' }));
		expect(card.getByText('Movies · Collection · director')).toBeInTheDocument();
		const list = seen.find((r) => new URL(r.url).pathname === '/api/v1/proposals')!;
		expect(new URL(list.url).searchParams.toString()).toBe('state=staged&limit=4');
		expect(card.getByText('Three Keaton features, none in a collection yet.')).toBeInTheDocument();
		expect(card.getByRole('img', { name: 'Sherlock Jr. and The General' })).toBeInTheDocument();
		expect(card.getByRole('link', { name: 'Look closer' })).toHaveAttribute('href', '/review/p1');

		await fireEvent.click(card.getByRole('button', { name: 'Approve' }));
		await waitFor(() =>
			expect(seen.some((r) => r.method === 'POST' && r.url.endsWith('/proposals/p1/state'))).toBe(
				true
			)
		);
		const post = seen.find((r) => r.method === 'POST')!;
		expect(await post.json()).toEqual({ state: 'approved' });
	});

	it('looks for more groups in every enabled library', async () => {
		const queued = { status: 202, body: { job: job('j1', 'queued', 0, 0), started: true } };
		const seen = stub({
			'GET /api/v1/home': { status: 200, body: { libraries: [movies, anime, westerns] } },
			'GET /api/v1/libraries/l3/items': { status: 200, body: { items: [], total: 0 } },
			'POST /api/v1/libraries/l1/categorize': queued,
			'POST /api/v1/libraries/l3/categorize': queued
		});
		render(Home, { libraries: [movies, anime, westerns], name: 'Mike', admin: true, now });
		await fireEvent.click(await screen.findByRole('button', { name: 'Look for more groups' }));
		await waitFor(() => {
			const posted = seen.filter((r) => r.method === 'POST').map((r) => new URL(r.url).pathname);
			expect(posted.sort()).toEqual([
				'/api/v1/libraries/l1/categorize',
				'/api/v1/libraries/l3/categorize'
			]);
		});
	});

	it('hides admin actions from a member', async () => {
		stub();
		await show(false);
		expect(screen.queryByRole('button', { name: 'Look for more groups' })).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Auto-categorize' })).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Turn on' })).not.toBeInTheDocument();
		expect(screen.getByText('An admin can turn it on in Settings.')).toBeInTheDocument();
	});

	it('syncs a library and turns one on', async () => {
		const seen = stub({
			'POST /api/v1/connections/c1/sync': {
				status: 202,
				body: { job: { ...job('j2', 'queued', 0, 0), type: 'plex.sync' }, started: true }
			},
			'PUT /api/v1/admin/libraries/l2': { status: 200, body: { ...anime, enabled: true } }
		});
		await show();
		const card = within(screen.getByRole('article', { name: 'Movies' }));
		await fireEvent.click(card.getByRole('button', { name: 'Sync now' }));
		const off = within(screen.getByRole('article', { name: 'Anime' }));
		await fireEvent.click(off.getByRole('button', { name: 'Turn on' }));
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
		expect(card.getByText('Working')).toBeInTheDocument();

		stream.send('job', job('j1', 'running', 3, 8));
		expect(await card.findByText('Auto-categorizing · 3 of 8')).toBeInTheDocument();
		expect(card.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '3');
		expect(homes).toBe(1);

		stream.send('job', job('j1', 'succeeded', 8, 8));
		expect(await card.findByText('All good')).toBeInTheDocument();
		expect(homes).toBe(2);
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
		await fireEvent.input(box, { target: { value: 'Heist films' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/chat/c9'));
		const message = seen.find((r) => r.url.endsWith('/conversations/c9/messages'))!;
		expect(await message.json()).toEqual({ text: 'Heist films' });
	});

	it('picks the library to ask about in the box and remembers it', async () => {
		localStorage.setItem('mithrandir.library', 'l3');
		const seen = stub({
			'GET /api/v1/home': { status: 200, body: { libraries: [movies, anime, westerns] } },
			'GET /api/v1/libraries/l3/items': { status: 200, body: { items: [], total: 0 } },
			'POST /api/v1/libraries/l1/conversations': {
				status: 201,
				body: { id: 'c9', libraryId: 'l1', title: '', createdAt: '', updatedAt: '' }
			},
			'POST /api/v1/conversations/c9/messages': { status: 202, body: { message: { id: 'm1' } } }
		});
		render(Home, { libraries: [movies, anime, westerns], name: 'Mike', admin: true, now });
		const picker = screen.getByRole('combobox', { name: 'Ask about' });
		expect(picker).toHaveValue('l3');
		expect(
			within(picker)
				.getAllByRole('option')
				.map((o) => o.textContent)
		).toEqual(['Movies', 'Westerns']);
		expect(screen.getByRole('textbox', { name: 'Ask about Westerns' })).toBeInTheDocument();

		await fireEvent.change(picker, { target: { value: 'l1' } });
		expect(localStorage.getItem('mithrandir.library')).toBe('l1');
		await fireEvent.click(screen.getByRole('button', { name: 'A thriller for tonight' }));
		const box = screen.getByRole('textbox', { name: 'Ask about Movies' });
		expect(box).toHaveValue('A thriller for tonight');
		await fireEvent.click(screen.getByRole('button', { name: 'Ask' }));
		await waitFor(() => expect(goto).toHaveBeenCalledWith('/chat/c9'));
		expect(seen.some((r) => r.url.endsWith('/libraries/l3/conversations'))).toBe(false);
	});

	it('shows what waits across libraries and posters from each, whatever the top bar holds', async () => {
		nav.libraryId = 'l2';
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
					limit: 4
				}
			},
			'GET /api/v1/proposals/p2': { status: 200, body: tumbleweeds },
			'GET /api/v1/libraries/l3/items': {
				status: 200,
				body: { items: [film('i7', 'Stagecoach'), film('i8', 'Red River')], total: 9 }
			}
		});
		render(Home, { libraries: [movies, anime, westerns], name: 'Mike', admin: true, now });
		const waiting = within(screen.getByRole('region', { name: 'Waiting for you' }));
		expect(waiting.getByText('3 proposals waiting across 2 libraries')).toBeInTheDocument();
		const trails = within(await waiting.findByRole('article', { name: 'Dusty Trails' }));
		expect(trails.getByText('Westerns · Playlist · mood')).toBeInTheDocument();
		const keatons = within(waiting.getByRole('article', { name: 'Buster Keaton Comedies' }));
		expect(keatons.getByText('Movies · Collection · director')).toBeInTheDocument();

		const shelf = within(await screen.findByRole('list', { name: 'From your library' }));
		await waitFor(() =>
			expect(shelf.getAllByRole('link').map((a) => a.getAttribute('href'))).toEqual([
				'/libraries/l1/items/i3',
				'/libraries/l3/items/i7',
				'/libraries/l1/items/i4',
				'/libraries/l3/items/i8'
			])
		);

		// The top bar's library is not Home's business.
		nav.libraryId = 'l1';
		await Promise.resolve();
		expect(waiting.getByText('3 proposals waiting across 2 libraries')).toBeInTheDocument();
	});
});
