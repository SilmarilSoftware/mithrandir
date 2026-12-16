import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import LibraryStatus from './LibraryStatus.svelte';

const path = 'GET /api/v1/libraries/l1/index';
const index = (body: Record<string, unknown>) => ({
	status: 200,
	body: { state: 'none', itemsEmbedded: 0, itemsTotal: 0, ...body }
});

beforeEach(() => vi.stubGlobal('EventSource', FakeEventSource));
afterEach(() => vi.unstubAllGlobals());

describe('LibraryStatus', () => {
	it('says when the library synced, how much chat can search, and links to settings', async () => {
		stubApi({
			[path]: [
				index({
					state: 'building',
					job: {
						id: 'j1',
						type: 'index.library',
						status: 'queued',
						attempts: 1,
						progressDone: 0,
						progressTotal: 0
					}
				}),
				index({ state: 'ready', itemsEmbedded: 21, itemsTotal: 21 })
			]
		});
		render(LibraryStatus, { libraryId: 'l1', syncedAt: new Date().toISOString() });
		const line = screen.getByRole('status');
		expect(line).toHaveTextContent('Synced just now');
		expect(await screen.findByText(/· Indexing/)).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Library settings' })).toHaveAttribute(
			'href',
			'/settings/servers'
		);

		FakeEventSource.last!.send('job', {
			id: 'j1',
			type: 'index.library',
			status: 'succeeded',
			attempts: 1,
			progressDone: 21,
			progressTotal: 21
		});
		expect(await screen.findByText(/21 of 21 films ready for chat/)).toBeInTheDocument();
	});

	it('leaves chat out of a TV library’s line', () => {
		const seen = stubApi({});
		render(LibraryStatus, {
			libraryId: 'l2',
			mediaType: 'show',
			syncedAt: new Date().toISOString()
		});
		expect(screen.getByRole('status')).toHaveTextContent(/^Synced just now · Library settings$/);
		expect(seen).toEqual([]);
	});

	it('drops a film library’s index on moving to a TV library', async () => {
		stubApi({ [path]: [index({ state: 'ready', itemsEmbedded: 21, itemsTotal: 21 })] });
		const at = new Date().toISOString();
		const view = render(LibraryStatus, { libraryId: 'l1', syncedAt: at });
		expect(await screen.findByText(/21 of 21 films ready for chat/)).toBeInTheDocument();

		// The library page reuses this line when it moves to another library.
		await view.rerender({ libraryId: 'l2', mediaType: 'show', syncedAt: at });
		expect(screen.getByRole('status')).toHaveTextContent(/^Synced just now · Library settings$/);
	});

	it('says a library that never synced', () => {
		stubApi({ [path]: [index({})] });
		render(LibraryStatus, { libraryId: 'l1', syncedAt: null });
		expect(screen.getByRole('status')).toHaveTextContent('Not synced yet');
	});
});
