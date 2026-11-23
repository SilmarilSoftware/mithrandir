import { render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { setSession } from '$lib/session.svelte';
import { stubApi } from '$lib/testing/fetch';
import LibraryList from './LibraryList.svelte';

// FakeEventSource stands in for the browser's EventSource so a test can
// send events down the stream.
class FakeEventSource extends EventTarget {
	static last: FakeEventSource | undefined;
	closed = false;
	constructor(public url: string) {
		super();
		FakeEventSource.last = this;
	}
	close() {
		this.closed = true;
	}
	send(type: string, data: unknown) {
		this.dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) }));
	}
}

const movies = {
	id: 'l1',
	connectionId: 'c1',
	serverName: 'Basement',
	title: 'Movies',
	mediaType: 'movie',
	itemCount: 20,
	syncedAt: '2026-11-23T18:00:00Z',
	syncState: 'syncing' as const
};
const job = (status: 'queued' | 'running' | 'succeeded', done = 0) => ({
	id: 'j1',
	type: 'plex.sync',
	status,
	attempts: 1,
	progressDone: done,
	progressTotal: 125
});

beforeEach(() => {
	setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok');
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => vi.unstubAllGlobals());

describe('LibraryList', () => {
	it('lists libraries with their server, count and sync state', () => {
		stubApi({});
		render(LibraryList, { libraries: [{ ...movies, syncState: 'synced' }], syncs: [] });
		const row = within(screen.getByRole('listitem', { name: 'Movies' }));
		expect(row.getByRole('link', { name: 'Movies' })).toHaveAttribute('href', '/libraries/l1');
		expect(row.getByText('Basement · 20 movies')).toBeInTheDocument();
		expect(row.getByText(/^Synced /)).toBeInTheDocument();
	});

	it('points to the servers page when there is nothing yet', () => {
		stubApi({});
		render(LibraryList, { libraries: [], syncs: [] });
		expect(screen.getByRole('link', { name: 'Connect a Plex server' })).toHaveAttribute(
			'href',
			'/servers'
		);
	});

	it('shows live sync progress and reloads when the sync finishes', async () => {
		const seen = stubApi({
			'GET /api/v1/libraries': {
				status: 200,
				body: { libraries: [{ ...movies, itemCount: 125, syncState: 'synced' }], syncs: [] }
			}
		});
		render(LibraryList, {
			libraries: [movies],
			syncs: [{ connectionId: 'c1', job: job('queued') }]
		});
		expect(screen.getByRole('status')).toHaveTextContent('waiting to start');
		const stream = FakeEventSource.last!;
		expect(stream.url).toBe('/api/v1/events');

		stream.send('job', job('running', 40));
		expect(await screen.findByText('Syncing: 40 of 125 movies')).toBeInTheDocument();
		expect(seen).toHaveLength(0);

		stream.send('job', job('succeeded', 125));
		expect(await screen.findByText('Basement · 125 movies')).toBeInTheDocument();
		expect(screen.queryByRole('status')).not.toBeInTheDocument();
		expect(seen).toHaveLength(1);
	});
});
