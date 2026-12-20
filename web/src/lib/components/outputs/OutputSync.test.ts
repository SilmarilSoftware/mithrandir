import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { lostTrack, readBackDelays, type Job } from '#lib/events.ts';
import type { OutputDetail } from '#lib/outputs/drift.ts';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import OutputSync from './OutputSync.svelte';

const pull = 'POST /api/v1/outputs/o1/pull';
const resync = 'POST /api/v1/outputs/o1/resync';
const film = (id: string, title: string) => ({ id, title, year: 1924 });
const detail = (over: Partial<OutputDetail> = {}) =>
	({
		id: 'o1',
		libraryId: 'l1',
		kind: 'collection',
		title: 'Keaton at His Best',
		items: [film('i1', 'Sherlock Jr.'), film('i2', 'The General')],
		drift: { status: 'in_sync', checkedAt: null, inPlexOnly: [], notInPlex: [] },
		...over
	}) as OutputDetail;
const job = (type: string, over: Partial<Job> = {}): Job => ({
	id: 'j1',
	type,
	status: 'queued',
	attempts: 0,
	progressDone: 0,
	progressTotal: 0,
	...over
});
const posts = (seen: { method: string }[]) => seen.filter((r) => r.method === 'POST');

beforeEach(() => {
	FakeEventSource.last = undefined;
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

describe('OutputSync from Plex', () => {
	it('starts at once, follows the job and reloads when it succeeds', async () => {
		const seen = stubApi({
			[pull]: { status: 202, body: { job: job('output.pull'), started: true } }
		});
		const onsynced = vi.fn();
		const { component } = render(OutputSync, { output: detail(), direction: 'from', onsynced });
		component.start();
		// The job starts only once the stream listens, so its end is not missed.
		expect(posts(seen)).toHaveLength(0);
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(posts(seen)).toHaveLength(1));
		expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
		await vi.waitFor(() =>
			expect(screen.getByRole('status')).toHaveTextContent('Waiting to sync from Plex…')
		);
		FakeEventSource.last!.send('job', job('output.pull', { status: 'running' }));
		await vi.waitFor(() =>
			expect(screen.getByRole('status')).toHaveTextContent('Syncing from Plex…')
		);
		FakeEventSource.last!.send('job', job('output.pull', { status: 'succeeded' }));
		await vi.waitFor(() => expect(onsynced).toHaveBeenCalledOnce());
		expect(FakeEventSource.last!.closed).toBe(true);
	});

	it('catches up after the stream reconnects mid-job', async () => {
		stubApi({
			[pull]: { status: 202, body: { job: job('output.pull'), started: true } },
			'GET /api/v1/jobs/j1': {
				status: 200,
				body: { job: job('output.pull', { status: 'succeeded' }) }
			}
		});
		const onsynced = vi.fn();
		const { component } = render(OutputSync, { output: detail(), direction: 'from', onsynced });
		component.start();
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Waiting'));
		// The job ended while the stream was down, so its event never came.
		FakeEventSource.last!.send('ready', {});
		await vi.waitFor(() => expect(onsynced).toHaveBeenCalledOnce());
		expect(FakeEventSource.last!.closed).toBe(true);
	});

	it('says why when it fails', async () => {
		stubApi({ [pull]: { status: 202, body: { job: job('output.pull'), started: true } } });
		const onsynced = vi.fn();
		const { component } = render(OutputSync, { output: detail(), direction: 'from', onsynced });
		component.start();
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Waiting'));
		FakeEventSource.last!.send(
			'job',
			job('output.pull', {
				status: 'failed',
				error:
					'some movies in it in Plex are not in Mithrandir yet; sync the library, then try again'
			})
		);
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'The collection was not synced from Plex: some movies in it in Plex are not in Mithrandir yet'
		);
		expect(onsynced).not.toHaveBeenCalled();
	});

	it('shows a refused start', async () => {
		stubApi({
			[pull]: {
				status: 409,
				body: { detail: 'a sync to Plex of this collection or playlist is running' }
			}
		});
		const { component } = render(OutputSync, {
			output: detail(),
			direction: 'from',
			onsynced: vi.fn()
		});
		component.start();
		await FakeEventSource.connect();
		expect(await screen.findByRole('alert')).toHaveTextContent('a sync to Plex');
	});

	it('says it lost track when the job cannot be read back after a reconnect', async () => {
		stubApi({
			[pull]: { status: 202, body: { job: job('output.pull'), started: true } },
			'GET /api/v1/jobs/j1': { status: 503 }
		});
		const onsynced = vi.fn();
		const { component } = render(OutputSync, { output: detail(), direction: 'from', onsynced });
		component.start();
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Waiting'));
		vi.useFakeTimers();
		FakeEventSource.last!.send('ready', {});
		await vi.advanceTimersByTimeAsync(readBackDelays.reduce((a, b) => a + b, 0));
		expect(await screen.findByRole('alert')).toHaveTextContent(lostTrack);
		expect(screen.getByRole('status')).toHaveTextContent('');
		expect(onsynced).not.toHaveBeenCalled();
	});
});

describe('OutputSync to Plex', () => {
	it('asks first, then follows the job', async () => {
		const seen = stubApi({
			[resync]: { status: 202, body: { job: job('output.resync'), started: true } }
		});
		const onsynced = vi.fn();
		const { component } = render(OutputSync, { output: detail(), direction: 'to', onsynced });
		component.start();
		const dialog = within(await screen.findByRole('dialog'));
		expect(
			dialog.getByText('Make “Keaton at His Best” in Plex match Mithrandir?')
		).toBeInTheDocument();
		expect(
			dialog.getByText(/Plex gets exactly the 2 movies Mithrandir has for this collection/)
		).toBeInTheDocument();
		expect(seen).toHaveLength(0);
		await fireEvent.click(dialog.getByRole('button', { name: 'Sync to Plex' }));
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(posts(seen)).toHaveLength(1));
		await vi.waitFor(() =>
			expect(screen.getByRole('status')).toHaveTextContent('Waiting to sync to Plex…')
		);
		FakeEventSource.last!.send('job', job('output.resync', { status: 'succeeded' }));
		await vi.waitFor(() => expect(onsynced).toHaveBeenCalledOnce());
	});

	it('says what it changes when the last sync saw Plex change', async () => {
		stubApi({});
		const { component } = render(OutputSync, {
			output: detail({
				drift: {
					status: 'drifted',
					checkedAt: '2026-11-27T11:55:00Z',
					inPlexOnly: [film('i3', 'Seven Chances'), film('i4', 'Steamboat Bill, Jr.')],
					notInPlex: [film('i2', 'The General')]
				}
			}),
			direction: 'to',
			onsynced: vi.fn()
		});
		component.start();
		expect(
			await screen.findByText(
				'As of the last sync, this puts back 1 movie and takes out 2 movies added in Plex. Movies stay in your library.'
			)
		).toBeInTheDocument();
	});

	it('does nothing when canceled', async () => {
		const seen = stubApi({});
		const { component } = render(OutputSync, {
			output: detail(),
			direction: 'to',
			onsynced: vi.fn()
		});
		component.start();
		await fireEvent.click(
			within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cancel' })
		);
		await vi.waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
		expect(seen).toHaveLength(0);
		expect(FakeEventSource.last).toBeUndefined();
	});

	it('says why when it fails', async () => {
		stubApi({ [resync]: { status: 202, body: { job: job('output.resync'), started: true } } });
		const { component } = render(OutputSync, {
			output: detail({ kind: 'playlist' }),
			direction: 'to',
			onsynced: vi.fn()
		});
		component.start();
		await fireEvent.click(
			within(await screen.findByRole('dialog')).getByRole('button', { name: 'Sync to Plex' })
		);
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Waiting'));
		FakeEventSource.last!.send(
			'job',
			job('output.resync', { status: 'failed', error: 'Plex is down' })
		);
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'The playlist was not synced to Plex: Plex is down.'
		);
	});
});
