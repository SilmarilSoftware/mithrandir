import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { setSession } from '#lib/session.svelte.ts';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import IndexStatus from './IndexStatus.svelte';

const path = '/api/v1/libraries/l1/index';
const job = (status: string, progressDone = 0, progressTotal = 0, error?: string) => ({
	id: 'j1',
	type: 'index.library',
	status,
	attempts: 1,
	progressDone,
	progressTotal,
	error
});
const state = (body: Record<string, unknown> = {}) => ({
	status: 200,
	body: { state: 'none', itemsEmbedded: 0, itemsTotal: 0, model: 'nomic-embed-text', ...body }
});
const noModel = 'no embedding model is picked, so this library has no semantic index';

beforeEach(() => vi.stubGlobal('EventSource', FakeEventSource));
afterEach(() => vi.unstubAllGlobals());

describe('IndexStatus', () => {
	it('follows a running index job to ready', async () => {
		stubApi({
			[`GET ${path}`]: [
				state({ state: 'building', job: job('queued') }),
				state({
					state: 'building',
					job: job('running', 10, 40),
					itemsEmbedded: 60,
					itemsTotal: 90
				}),
				state({
					state: 'ready',
					itemsEmbedded: 90,
					itemsTotal: 90,
					readyAt: '2026-11-26T07:00:00Z'
				})
			]
		});
		render(IndexStatus, { libraryId: 'l1' });
		expect(await screen.findByText('Waiting to start.')).toBeInTheDocument();

		const stream = FakeEventSource.last!;
		stream.send('job', job('running', 10, 40));
		expect(await screen.findByText('10 of 40 changed titles embedded')).toBeInTheDocument();
		expect(screen.getByRole('progressbar', { name: 'Indexing progress' })).toHaveAttribute(
			'aria-valuenow',
			'10'
		);

		stream.send('job', job('succeeded', 40, 40));
		expect(
			await screen.findByText('Ready. 90 titles indexed with nomic-embed-text.')
		).toBeInTheDocument();
	});

	it('reloads after the stream reconnects', async () => {
		const seen = stubApi({
			[`GET ${path}`]: [
				state({ state: 'building', job: job('running', 1, 4) }),
				state({ state: 'ready', itemsEmbedded: 4, itemsTotal: 4 })
			]
		});
		render(IndexStatus, { libraryId: 'l1' });
		expect(await screen.findByText('1 of 4 changed titles embedded')).toBeInTheDocument();
		FakeEventSource.last!.send('ready', {});
		expect(await screen.findByText(/Ready\. 4 titles indexed/)).toBeInTheDocument();
		expect(seen.length).toBeGreaterThanOrEqual(2);
	});

	it('says why an index run failed', async () => {
		stubApi({
			[`GET ${path}`]: state({
				state: 'failed',
				error: 'embed: connection refused',
				itemsEmbedded: 3,
				itemsTotal: 9
			})
		});
		render(IndexStatus, { libraryId: 'l1' });
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'Indexing stopped: embed: connection refused. It continues after the next sync.'
		);
	});

	it('sends an admin with no embed model to the model settings', async () => {
		setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok');
		stubApi({ [`GET ${path}`]: state({ model: undefined, unavailable: noModel }) });
		render(IndexStatus, { libraryId: 'l1' });
		expect(await screen.findByText(noModel, { exact: false })).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Pick an embedding model' })).toHaveAttribute(
			'href',
			'/settings/models'
		);
	});

	it('tells anyone else to ask an admin', async () => {
		setSession({ id: 'u2', username: 'friend', displayName: 'Friend', role: 'member' }, 'tok');
		stubApi({ [`GET ${path}`]: state({ model: undefined, unavailable: noModel }) });
		render(IndexStatus, { libraryId: 'l1' });
		expect(await screen.findByText(/Ask an admin to pick one\./)).toBeInTheDocument();
		expect(screen.queryByRole('link')).not.toBeInTheDocument();
	});
});
