import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Job } from '#lib/events.ts';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import DatabaseSpace from './DatabaseSpace.svelte';

const post = 'POST /api/v1/admin/database/compact';
const job = (over: Partial<Job> = {}): Job => ({
	id: 'j1',
	type: 'database.compact',
	status: 'queued',
	attempts: 0,
	progressDone: 0,
	progressTotal: 0,
	...over
});
const upgraded = { fileBytes: 2_300_000_000, freeBytes: 1_400_000_000 };

beforeEach(() => {
	FakeEventSource.last = undefined;
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => vi.unstubAllGlobals());

describe('DatabaseSpace', () => {
	it('compacts, follows the job and shows the new size', async () => {
		const seen = stubApi({
			[post]: { status: 202, body: { job: job() } },
			'GET /api/v1/admin/database': { status: 200, body: { fileBytes: 900_000_000, freeBytes: 0 } }
		});
		render(DatabaseSpace, { space: upgraded });
		expect(screen.getByTestId('database-space')).toHaveTextContent(
			'The database is 2.3 GB, of which 1.4 GB is free space.'
		);
		const button = screen.getByRole('button', { name: 'Compact database' });
		await fireEvent.click(button);
		// The job starts only once the stream listens, so its end is not missed.
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(0);
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('Compacting'));
		expect(button).toBeDisabled();
		FakeEventSource.last!.send('job', job({ status: 'succeeded' }));
		await vi.waitFor(() =>
			expect(screen.getByTestId('database-space')).toHaveTextContent(
				'The database is 900.0 MB, of which 0.0 MB is free space.'
			)
		);
		expect(FakeEventSource.last!.closed).toBe(true);
		// Nothing is left to give back.
		expect(button).toBeDisabled();
	});

	it('says why compacting failed and lets the admin try again', async () => {
		stubApi({ [post]: { status: 202, body: { job: job() } } });
		render(DatabaseSpace, { space: upgraded });
		await fireEvent.click(screen.getByRole('button', { name: 'Compact database' }));
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(screen.getByRole('status')).toBeInTheDocument());
		FakeEventSource.last!.send(
			'job',
			job({ status: 'failed', error: 'compact database: database or disk is full' })
		);
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'The database was not compacted: compact database: database or disk is full.'
		);
		expect(screen.getByRole('button', { name: 'Compact database' })).toBeEnabled();
	});

	it('has nothing to compact without free space', () => {
		render(DatabaseSpace, { space: { fileBytes: 830_000_000, freeBytes: 0 } });
		expect(screen.getByRole('button', { name: 'Compact database' })).toBeDisabled();
	});
});
