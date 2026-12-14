import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ActivityEntry } from '#lib/activity/activity.ts';
import { stubApi } from '#lib/testing/fetch.ts';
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

// No event stream in jsdom: the list only needs it to exist.
class FakeEventSource {
	addEventListener() {}
	close() {}
}

beforeEach(() => vi.stubGlobal('EventSource', FakeEventSource));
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
});
