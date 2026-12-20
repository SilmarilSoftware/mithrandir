import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { connectTimeout, type Job } from '#lib/events.ts';
import type { OutputDetail } from '#lib/outputs/drift.ts';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import OutputFilms from './OutputFilms.svelte';

const put = 'PUT /api/v1/outputs/o1/items';
const film = (id: string, title: string) => ({ id, title, year: 1924 });
const output = {
	id: 'o1',
	libraryId: 'l1',
	kind: 'collection',
	title: 'Keaton at His Best',
	items: [film('i1', 'Sherlock Jr.'), film('i2', 'The General')]
} as OutputDetail;
const job = (over: Partial<Job> = {}): Job => ({
	id: 'j1',
	type: 'output.update',
	status: 'queued',
	attempts: 0,
	progressDone: 0,
	progressTotal: 0,
	...over
});

beforeEach(() => {
	FakeEventSource.last = undefined;
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

async function editTo(add: string) {
	await fireEvent.click(screen.getByRole('button', { name: 'Add or remove movies' }));
	// Nothing to save until the films change.
	expect(screen.getByRole('button', { name: 'Save to Plex' })).toBeDisabled();
	await fireEvent.click(screen.getByRole('button', { name: 'Remove The General' }));
	await fireEvent.click(screen.getByRole('button', { name: 'Add a movie' }));
	await fireEvent.input(screen.getByRole('combobox', { name: 'Search the library' }), {
		target: { value: 'seven' }
	});
	await fireEvent.click(await screen.findByRole('option', { name: new RegExp(add) }));
}

describe('OutputFilms', () => {
	it('saves the edited movies, follows the update job and reloads when it succeeds', async () => {
		const seen = stubApi({
			'GET /api/v1/libraries/l1/items': {
				status: 200,
				body: { items: [film('i3', 'Seven Chances')] }
			},
			[put]: { status: 202, body: { job: job() } }
		});
		const onsaved = vi.fn();
		render(OutputFilms, { output, onsaved });
		expect(screen.queryByRole('button', { name: 'Save to Plex' })).not.toBeInTheDocument();
		await editTo('Seven Chances');
		const titles = within(screen.getByRole('list', { name: 'Titles' }));
		expect(titles.getAllByRole('listitem').map((li) => li.getAttribute('aria-label'))).toEqual([
			'Sherlock Jr.',
			'Seven Chances'
		]);
		expect(screen.getByText('Nothing changes in Plex until you save.')).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: 'Save to Plex' }));
		// The job starts only once the stream listens, so its end is not missed.
		expect(seen.find((r) => r.method === 'PUT')).toBeUndefined();
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(seen.find((r) => r.method === 'PUT')).toBeDefined());
		const sent = seen.find((r) => r.method === 'PUT')!;
		expect(JSON.parse(await sent.text())).toEqual({ itemIds: ['i1', 'i3'] });
		await vi.waitFor(() =>
			expect(screen.getByText('Waiting to change it in Plex…')).toBeInTheDocument()
		);
		FakeEventSource.last!.send('job', job({ status: 'running' }));
		await vi.waitFor(() => expect(screen.getByText('Changing it in Plex…')).toBeInTheDocument());
		FakeEventSource.last!.send('job', job({ status: 'succeeded' }));
		await vi.waitFor(() => expect(onsaved).toHaveBeenCalledOnce());
		expect(FakeEventSource.last!.closed).toBe(true);
		expect(await screen.findByRole('button', { name: 'Add or remove movies' })).toBeInTheDocument();
	});

	it('keeps the edit and says what happened when the update fails', async () => {
		stubApi({
			'GET /api/v1/libraries/l1/items': {
				status: 200,
				body: { items: [film('i3', 'Seven Chances')] }
			},
			[put]: { status: 202, body: { job: job() } }
		});
		const onsaved = vi.fn();
		render(OutputFilms, { output, onsaved });
		await editTo('Seven Chances');
		await fireEvent.click(screen.getByRole('button', { name: 'Save to Plex' }));
		await FakeEventSource.connect();
		await vi.waitFor(() =>
			expect(screen.getByText('Waiting to change it in Plex…')).toBeInTheDocument()
		);
		FakeEventSource.last!.send('job', job({ status: 'failed', error: 'connection reset' }));
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'Plex was not updated as asked: connection reset.'
		);
		expect(onsaved).not.toHaveBeenCalled();
		expect(screen.getByRole('listitem', { name: 'Seven Chances' })).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Save to Plex' })).toBeEnabled();
	});

	it('shows a refused save', async () => {
		stubApi({
			'GET /api/v1/libraries/l1/items': {
				status: 200,
				body: { items: [film('i3', 'Seven Chances')] }
			},
			[put]: {
				status: 409,
				body: { detail: 'an update of this collection or playlist is already running' }
			}
		});
		render(OutputFilms, { output, onsaved: vi.fn() });
		await editTo('Seven Chances');
		await fireEvent.click(screen.getByRole('button', { name: 'Save to Plex' }));
		await FakeEventSource.connect();
		expect(await screen.findByRole('alert')).toHaveTextContent('already running');
	});

	it('starts nothing and offers to try again when live updates do not connect', async () => {
		const seen = stubApi({
			'GET /api/v1/libraries/l1/items': {
				status: 200,
				body: { items: [film('i3', 'Seven Chances')] }
			},
			[put]: { status: 202, body: { job: job() } }
		});
		render(OutputFilms, { output, onsaved: vi.fn() });
		await editTo('Seven Chances');
		vi.useFakeTimers();
		await fireEvent.click(screen.getByRole('button', { name: 'Save to Plex' }));
		expect(screen.getByText('Saving…')).toBeInTheDocument();
		await vi.advanceTimersByTimeAsync(connectTimeout);
		vi.useRealTimers();
		expect(await screen.findByRole('alert')).toHaveTextContent('Live updates did not connect');
		expect(seen.filter((r) => r.method === 'PUT')).toHaveLength(0);
		expect(FakeEventSource.last!.closed).toBe(true);
		expect(screen.getByRole('button', { name: 'Save to Plex' })).toBeEnabled();
	});
});
