import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ActivityEntry } from '#lib/activity/activity.ts';
import { stubApi, type Reply } from '#lib/testing/fetch.ts';
import ActivityList from './ActivityList.svelte';

const now = () => new Date('2026-12-13T20:00:00Z');

const autoAdded: ActivityEntry = {
	id: 'e2',
	kind: 'auto_added',
	automatic: true,
	target: 'collection',
	title: 'Christmas',
	outputId: 'o1',
	libraryId: 'l1',
	added: 1,
	removed: 0,
	addedFilms: [{ title: 'Prep & Landing', year: 2009 }],
	removedFilms: [],
	autoAdditionId: 'x1',
	at: '2026-12-13T19:00:00Z'
};

const deleted: ActivityEntry = {
	id: 'e1',
	kind: 'deleted',
	automatic: false,
	target: 'playlist',
	title: 'Old favourites',
	libraryId: 'l1',
	added: 0,
	removed: 0,
	addedFilms: [],
	removedFilms: [],
	at: '2026-12-10T19:00:00Z'
};

const older: ActivityEntry = {
	...deleted,
	id: 'e0',
	kind: 'created',
	added: 2,
	addedFilms: [{ title: 'Elf' }, { title: 'Up' }],
	at: '2026-12-09T19:00:00Z'
};

const job = {
	id: 'j1',
	type: 'output.update',
	status: 'queued',
	attempts: 0,
	progressDone: 0,
	progressTotal: 0
};

// No event stream in jsdom: a fake one the tests send job events through.
let listeners: Record<string, (e: MessageEvent) => void> = {};
class FakeEventSource {
	addEventListener(type: string, listener: (e: MessageEvent) => void) {
		listeners[type] = listener;
	}
	close() {}
}
const sendJob = (j: typeof job) =>
	listeners.job(new MessageEvent('job', { data: JSON.stringify(j) }));

beforeEach(() => {
	listeners = {};
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => vi.unstubAllGlobals());

const libraries = new Map<string, string>();

describe('ActivityList', () => {
	it('says when nothing has changed yet', () => {
		stubApi({});
		render(ActivityList, { entries: [], libraries, now });
		expect(screen.getByText('Nothing has changed yet')).toBeInTheDocument();
	});

	it('lists changes under their day, linking what Mithrandir still manages', () => {
		stubApi({});
		render(ActivityList, {
			entries: [autoAdded, deleted],
			libraries: new Map([['l1', 'Movies · JVision']]),
			now
		});
		const today = within(screen.getByRole('region', { name: 'Today' }));
		expect(today.getByRole('link', { name: 'Christmas' })).toHaveAttribute(
			'href',
			'/collections/o1'
		);
		expect(today.getByText('Prep & Landing')).toBeInTheDocument();
		expect(today.getByText(/Automatic · Movies · JVision ·/)).toBeInTheDocument();
		const earlier = within(screen.getByRole('region', { name: 'Thu, Dec 10' }));
		expect(earlier.getByText('Old favourites')).toBeInTheDocument();
		expect(earlier.queryByRole('link')).toBeNull();
	});

	it('words each change in its library’s terms: movies or shows', () => {
		stubApi({});
		const added = { ...older, kind: 'added' as const, addedFilms: [] };
		const shows = { ...added, id: 'e3', libraryId: 'l2', title: 'Star Trek' };
		render(ActivityList, {
			entries: [added, shows],
			libraries,
			mediaTypes: new Map([
				['l1', 'movie'],
				['l2', 'show']
			]),
			now
		});
		expect(screen.getByText('2 movies')).toBeInTheDocument();
		expect(screen.getByText('2 shows')).toBeInTheDocument();
	});

	it('undoes an auto addition and reads the list again', async () => {
		const seen = stubApi({
			'POST /api/v1/auto-additions/x1/undo': { status: 202, body: { job } },
			'GET /api/v1/activity': {
				status: 200,
				body: { entries: [{ ...autoAdded, autoAdditionId: undefined, undone: true }] }
			}
		});
		render(ActivityList, { entries: [autoAdded], libraries, now });
		await fireEvent.click(
			screen.getByRole('button', { name: 'Undo adding Prep & Landing to Christmas' })
		);
		await waitFor(() => expect(screen.getByText(/Automatic · Undone/)).toBeInTheDocument());
		expect(screen.queryByRole('button', { name: /Undo/ })).toBeNull();
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1);
	});

	it('loads older changes from the cursor', async () => {
		const seen = stubApi({
			'GET /api/v1/activity': { status: 200, body: { entries: [older] } }
		});
		render(ActivityList, { entries: [deleted], next: '123.e1', libraries, now });
		await fireEvent.click(screen.getByRole('button', { name: 'Show older changes' }));
		await waitFor(() => expect(screen.getByText('Elf and Up')).toBeInTheDocument());
		expect(new URL(seen[0].url).searchParams.get('cursor')).toBe('123.e1');
		expect(screen.queryByRole('button', { name: 'Show older changes' })).toBeNull();
	});

	it('puts its buttons back when the server cannot be reached', async () => {
		stubApi({
			'GET /api/v1/activity': () => {
				throw new TypeError('Failed to fetch');
			},
			'POST /api/v1/auto-additions/x1/undo': () => {
				throw new TypeError('Failed to fetch');
			}
		});
		render(ActivityList, { entries: [autoAdded], next: '123.e2', libraries, now });
		const show = screen.getByRole('button', { name: 'Show older changes' });
		await fireEvent.click(show);
		await waitFor(() => expect(show).toBeEnabled());
		const undo = screen.getByRole('button', { name: 'Undo adding Prep & Landing to Christmas' });
		await fireEvent.click(undo);
		await waitFor(() => expect(undo).toBeEnabled());
		expect(screen.getByText('Christmas')).toBeInTheDocument();
	});

	it('drops an older page that a refresh overtook, keeping the refreshed cursor', async () => {
		const fresh: ActivityEntry = { ...autoAdded, id: 'e3', at: '2026-12-13T19:30:00Z' };
		let olderPage: (r: Reply) => void = () => {};
		const seen = stubApi({
			'GET /api/v1/activity': (request) => {
				if (!new URL(request.url).searchParams.has('cursor'))
					return { status: 200, body: { entries: [fresh, autoAdded], next: '456.e2' } };
				return new Promise<Reply>((resolve) => (olderPage = resolve));
			}
		});
		render(ActivityList, { entries: [autoAdded, deleted], next: '123.e1', libraries, now });
		await fireEvent.click(screen.getByRole('button', { name: 'Show older changes' }));
		sendJob({ ...job, status: 'succeeded' });
		await waitFor(() => expect(screen.queryByText('Old favourites')).toBeNull());
		olderPage({ status: 200, body: { entries: [older], next: '999.e0' } });
		const show = screen.getByRole('button', { name: 'Show older changes' });
		await waitFor(() => expect(show).toBeEnabled());
		await fireEvent.click(show);
		await waitFor(() => expect(seen).toHaveLength(3));
		expect(screen.queryByText('Elf and Up')).toBeNull();
		expect(new URL(seen[2].url).searchParams.get('cursor')).toBe('456.e2');
	});

	it('refreshes every change shown, past the 100 a page the API gives', async () => {
		const many = (from: number, n: number): ActivityEntry[] =>
			Array.from({ length: n }, (_, i) => ({
				...deleted,
				id: `m${from + i}`,
				title: `Playlist ${from + i}`
			}));
		const seen = stubApi({
			'GET /api/v1/activity': (request) =>
				new URL(request.url).searchParams.get('cursor') === 'c1'
					? { status: 200, body: { entries: many(100, 20), next: 'c2' } }
					: { status: 200, body: { entries: many(0, 100), next: 'c1' } }
		});
		render(ActivityList, { entries: many(0, 120), next: 'old', libraries, now });
		sendJob({ ...job, status: 'succeeded' });
		await waitFor(() => expect(seen).toHaveLength(2));
		const query = (i: number) => new URL(seen[i].url).searchParams;
		expect(query(0).get('limit')).toBe('100');
		expect(query(1).get('cursor')).toBe('c1');
		expect(query(1).get('limit')).toBe('20');
		await waitFor(() => expect(screen.getByText('Playlist 119')).toBeInTheDocument());
		expect(screen.getByRole('button', { name: 'Show older changes' })).toBeInTheDocument();
	});
});
