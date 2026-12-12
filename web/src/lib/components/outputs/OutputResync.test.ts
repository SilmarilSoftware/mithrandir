import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { lostTrack, readBackDelays, type Job } from '#lib/events.ts';
import type { OutputDetail } from '#lib/outputs/drift.ts';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import OutputResync from './OutputResync.svelte';

const post = 'POST /api/v1/outputs/o1/resync';
const output = {
	id: 'o1',
	libraryId: 'l1',
	kind: 'collection',
	title: 'Keaton at His Best',
	items: [{ id: 'i1', title: 'Sherlock Jr.', year: 1924 }]
} as OutputDetail;
const job = (over: Partial<Job> = {}): Job => ({
	id: 'j1',
	type: 'output.resync',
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

describe('OutputResync', () => {
	it('re-syncs, follows the job and reloads when it succeeds', async () => {
		const seen = stubApi({ [post]: { status: 202, body: { job: job(), started: true } } });
		const onsynced = vi.fn();
		render(OutputResync, { output, onsynced });
		await fireEvent.click(screen.getByRole('button', { name: 'Re-sync' }));
		// The job starts only once the stream listens, so its end is not missed.
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(0);
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1));
		await vi.waitFor(() =>
			expect(screen.getByText('Waiting to re-sync it in Plex…')).toBeInTheDocument()
		);
		expect(screen.getByRole('button', { name: 'Re-sync' })).toBeDisabled();
		FakeEventSource.last!.send('job', job({ status: 'running' }));
		await vi.waitFor(() => expect(screen.getByText('Re-syncing it in Plex…')).toBeInTheDocument());
		FakeEventSource.last!.send('job', job({ status: 'succeeded' }));
		await vi.waitFor(() => expect(onsynced).toHaveBeenCalledOnce());
		expect(FakeEventSource.last!.closed).toBe(true);
	});

	it('catches up after the stream reconnects mid-job', async () => {
		stubApi({
			[post]: { status: 202, body: { job: job(), started: true } },
			'GET /api/v1/jobs/j1': { status: 200, body: { job: job({ status: 'succeeded' }) } }
		});
		const onsynced = vi.fn();
		render(OutputResync, { output, onsynced });
		await fireEvent.click(screen.getByRole('button', { name: 'Re-sync' }));
		await FakeEventSource.connect();
		await vi.waitFor(() =>
			expect(screen.getByText('Waiting to re-sync it in Plex…')).toBeInTheDocument()
		);
		// The job ended while the stream was down, so its event never came.
		FakeEventSource.last!.send('ready', {});
		await vi.waitFor(() => expect(onsynced).toHaveBeenCalledOnce());
		expect(FakeEventSource.last!.closed).toBe(true);
	});

	it('says it lost track when the job cannot be read back after a reconnect', async () => {
		stubApi({
			[post]: { status: 202, body: { job: job(), started: true } },
			'GET /api/v1/jobs/j1': { status: 503 }
		});
		const onsynced = vi.fn();
		render(OutputResync, { output, onsynced });
		await fireEvent.click(screen.getByRole('button', { name: 'Re-sync' }));
		await FakeEventSource.connect();
		await vi.waitFor(() =>
			expect(screen.getByText('Waiting to re-sync it in Plex…')).toBeInTheDocument()
		);
		vi.useFakeTimers();
		FakeEventSource.last!.send('ready', {});
		await vi.advanceTimersByTimeAsync(readBackDelays.reduce((a, b) => a + b, 0));
		expect(await screen.findByRole('alert')).toHaveTextContent(lostTrack);
		// The control is free again rather than stuck on "Waiting…".
		expect(screen.getByRole('button', { name: 'Re-sync' })).toBeEnabled();
		expect(FakeEventSource.last!.closed).toBe(true);
		expect(onsynced).not.toHaveBeenCalled();
	});

	it('says why when the re-sync fails', async () => {
		stubApi({ [post]: { status: 202, body: { job: job(), started: true } } });
		const onsynced = vi.fn();
		render(OutputResync, { output, onsynced });
		await fireEvent.click(screen.getByRole('button', { name: 'Re-sync' }));
		await FakeEventSource.connect();
		await vi.waitFor(() =>
			expect(screen.getByText('Waiting to re-sync it in Plex…')).toBeInTheDocument()
		);
		FakeEventSource.last!.send(
			'job',
			job({ status: 'failed', error: 'server_owner_required: Plex does not report you' })
		);
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'The collection was not re-synced: server_owner_required'
		);
		expect(onsynced).not.toHaveBeenCalled();
		expect(screen.getByRole('button', { name: 'Re-sync' })).toBeEnabled();
	});

	it('shows a refused re-sync', async () => {
		stubApi({
			[post]: { status: 409, body: { detail: 'this collection or playlist is being deleted' } }
		});
		render(OutputResync, { output, onsynced: vi.fn() });
		await fireEvent.click(screen.getByRole('button', { name: 'Re-sync' }));
		await FakeEventSource.connect();
		expect(await screen.findByRole('alert')).toHaveTextContent('being deleted');
	});
});
