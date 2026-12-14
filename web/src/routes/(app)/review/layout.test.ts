import { fireEvent, render, screen } from '@testing-library/svelte';
import { createRawSnippet, flushSync } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { row } from '#lib/components/proposals/fixtures.ts';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { pickOption } from '#lib/testing/dropdown.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import Layout from './+layout.svelte';

type Navigated = (nav: { to: { url: URL } | null }) => void;
const navigated = vi.hoisted(() => [] as Navigated[]);
vi.mock('$app/navigation', () => ({
	goto: vi.fn(),
	afterNavigate: (fn: Navigated) => navigated.push(fn)
}));
vi.mock('$app/state', () => ({ page: { params: {}, data: {} } }));

const libraries = [
	{ id: 'l1', title: 'Movies', serverName: 'Basement' },
	{ id: 'l2', title: 'Anime', serverName: 'Basement' }
];
const children = createRawSnippet(() => ({ render: () => '<p>pane</p>' }));
const navigate = (path: string) =>
	flushSync(() =>
		navigated.forEach((fn) => fn({ to: { url: new URL(path, 'http://localhost') } }))
	);

beforeEach(() => {
	navigated.length = 0;
	vi.stubGlobal('EventSource', FakeEventSource);
	stubApi({
		'GET /api/v1/proposals': {
			status: 200,
			body: {
				proposals: [
					row(),
					row({ id: 'p2', title: 'Akira', libraryId: 'l2', libraryTitle: 'Anime' })
				],
				offset: 0,
				limit: 200
			}
		}
	});
});
afterEach(() => vi.unstubAllGlobals());

describe('the Review layout', () => {
	it('only prompts for a selection when the filtered queue has proposals', async () => {
		render(Layout, {
			data: {
				user: { id: 'u1', username: 'owner', displayName: 'Owner', role: 'admin' },
				libraries,
				library: '',
				tab: undefined,
				failure: ''
			},
			children
		});
		await screen.findByRole('button', { name: 'Waiting 2' });
		expect(screen.getByText('pane')).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'In Plex 0' }));
		expect(screen.getByText('Nothing has been added to Plex yet.')).toBeInTheDocument();
		expect(screen.queryByText('pane')).not.toBeInTheDocument();
	});

	it('narrows the queue to the library a ?library= link names every time it is followed', async () => {
		render(Layout, {
			data: {
				user: { id: 'u1', username: 'owner', displayName: 'Owner', role: 'admin' },
				libraries,
				library: 'l1',
				tab: undefined,
				failure: ''
			},
			children
		});
		navigate('/review?library=l1');
		const filter = await screen.findByRole('combobox', { name: 'Library' });
		expect(filter).toHaveTextContent('Movies');

		// The person widens the filter, then follows the same link again.
		await pickOption(filter, 'All libraries');
		flushSync();
		expect(filter).toHaveTextContent('All libraries');
		navigate('/review?library=l1');
		expect(filter).toHaveTextContent('Movies');

		// Opening a proposal, or a link without ?library=, keeps the filter.
		await pickOption(filter, 'Anime');
		navigate('/review/p2');
		navigate('/review');
		expect(filter).toHaveTextContent('Anime');

		// A library that is not one of the person's leaves the filter alone.
		navigate('/review?library=l9');
		expect(filter).toHaveTextContent('Anime');
	});
});
