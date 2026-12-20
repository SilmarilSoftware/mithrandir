import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Job } from '#lib/events.ts';
import type { OutputDetail } from '#lib/outputs/drift.ts';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import OutputDelete from './OutputDelete.svelte';

const del = 'DELETE /api/v1/outputs/o1';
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
	type: 'output.delete',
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
afterEach(() => vi.unstubAllGlobals());

async function confirm() {
	await fireEvent.click(screen.getByRole('button', { name: 'Delete collection' }));
	const dialog = within(await screen.findByRole('dialog'));
	expect(dialog.getByText('Delete “Keaton at His Best” from Plex?')).toBeInTheDocument();
	expect(
		dialog.getByText(
			'The collection goes from Plex for good. The 2 movies in it stay in your library.'
		)
	).toBeInTheDocument();
	await fireEvent.click(dialog.getByRole('button', { name: 'Delete' }));
}

describe('OutputDelete', () => {
	it('asks first, deletes nothing on cancel', async () => {
		const seen = stubApi({ [del]: { status: 202, body: { job: job(), started: true } } });
		render(OutputDelete, { output, ondeleted: vi.fn() });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete collection' }));
		const dialog = within(await screen.findByRole('dialog'));
		await fireEvent.click(dialog.getByRole('button', { name: 'Cancel' }));
		expect(seen.filter((r) => r.method === 'DELETE')).toHaveLength(0);
	});

	it('deletes after confirming, follows the job and leaves when it succeeds', async () => {
		const seen = stubApi({ [del]: { status: 202, body: { job: job(), started: true } } });
		const ondeleted = vi.fn();
		render(OutputDelete, { output, ondeleted });
		await confirm();
		// The job starts only once the stream listens, so its end is not missed.
		expect(seen.filter((r) => r.method === 'DELETE')).toHaveLength(0);
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(seen.filter((r) => r.method === 'DELETE')).toHaveLength(1));
		await vi.waitFor(() =>
			expect(screen.getByText('Waiting to delete it from Plex…')).toBeInTheDocument()
		);
		expect(screen.getByRole('button', { name: 'Delete collection' })).toBeDisabled();
		FakeEventSource.last!.send('job', job({ status: 'running' }));
		await vi.waitFor(() => expect(screen.getByText('Deleting it from Plex…')).toBeInTheDocument());
		FakeEventSource.last!.send('job', job({ status: 'succeeded' }));
		await vi.waitFor(() => expect(ondeleted).toHaveBeenCalledOnce());
		expect(FakeEventSource.last!.closed).toBe(true);
	});

	it('catches up with a failed delete after the stream reconnects', async () => {
		stubApi({
			[del]: { status: 202, body: { job: job(), started: true } },
			'GET /api/v1/jobs/j1': {
				status: 200,
				body: { job: job({ status: 'failed', error: 'plex unreachable' }) }
			}
		});
		const ondeleted = vi.fn();
		render(OutputDelete, { output, ondeleted });
		await confirm();
		await FakeEventSource.connect();
		await vi.waitFor(() =>
			expect(screen.getByText('Waiting to delete it from Plex…')).toBeInTheDocument()
		);
		FakeEventSource.last!.send('ready', {});
		expect(await screen.findByRole('alert')).toHaveTextContent('plex unreachable');
		expect(ondeleted).not.toHaveBeenCalled();
	});

	it('says why when the delete fails and stays', async () => {
		stubApi({ [del]: { status: 202, body: { job: job(), started: true } } });
		const ondeleted = vi.fn();
		render(OutputDelete, { output, ondeleted });
		await confirm();
		await FakeEventSource.connect();
		await vi.waitFor(() =>
			expect(screen.getByText('Waiting to delete it from Plex…')).toBeInTheDocument()
		);
		FakeEventSource.last!.send(
			'job',
			job({ status: 'failed', error: 'server_owner_required: Plex does not report you' })
		);
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'The collection was not deleted: server_owner_required'
		);
		expect(ondeleted).not.toHaveBeenCalled();
		expect(screen.getByRole('button', { name: 'Delete collection' })).toBeEnabled();
	});

	it('shows a refused delete', async () => {
		stubApi({
			[del]: {
				status: 409,
				body: { detail: 'an update of this collection or playlist is running' }
			}
		});
		render(OutputDelete, { output, ondeleted: vi.fn() });
		await confirm();
		await FakeEventSource.connect();
		expect(await screen.findByRole('alert')).toHaveTextContent('an update');
	});
});
