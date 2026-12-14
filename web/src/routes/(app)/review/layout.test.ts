import { fireEvent, render, screen } from '@testing-library/svelte';
import { createRawSnippet, flushSync } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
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
const state = vi.hoisted(() => ({ page: { params: {} as { id?: string }, data: {} } }));
vi.mock('$app/state', () => state);

const libraries = [
	{ id: 'l1', title: 'Movies', serverName: 'Basement' },
	{ id: 'l2', title: 'Anime', serverName: 'Basement' }
];
const children = createRawSnippet(() => ({ render: () => '<p>pane</p>' }));
/** Answers the layout's media query: side by side, or a phone. */
const sideBySide = (wide: boolean) =>
	vi.stubGlobal('matchMedia', () => ({
		matches: wide,
		addEventListener: () => {},
		removeEventListener: () => {}
	}));
const data = (library = '') => ({
	user: { id: 'u1', username: 'owner', displayName: 'Owner', role: 'admin' as const },
	libraries,
	library,
	tab: undefined,
	failure: ''
});
const opened = (id: string) =>
	expect(goto).toHaveBeenCalledWith(`/review/${id}`, { replace: true, reset: false });
const navigate = (path: string) =>
	flushSync(() =>
		navigated.forEach((fn) => fn({ to: { url: new URL(path, 'http://localhost') } }))
	);

beforeEach(() => {
	navigated.length = 0;
	state.page.params = {};
	vi.mocked(goto).mockClear();
	sideBySide(true);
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
	it('opens the first proposal of the tab and library side by side, in place of /review', async () => {
		render(Layout, { data: data(), children });
		await screen.findByRole('button', { name: 'Waiting 2' });
		opened('p1');

		// The library filter narrows what opens first.
		await pickOption(screen.getByRole('combobox', { name: 'Library' }), 'Anime');
		flushSync();
		opened('p2');

		// An empty tab opens nothing: the queue says why.
		vi.mocked(goto).mockClear();
		await fireEvent.click(screen.getByRole('button', { name: 'In Plex 0' }));
		expect(screen.getByText('Nothing has been added to Plex yet.')).toBeInTheDocument();
		expect(goto).not.toHaveBeenCalled();
	});

	it('opens nothing on a phone, where the queue is the page', async () => {
		sideBySide(false);
		render(Layout, { data: data(), children });
		await screen.findByRole('button', { name: 'Waiting 2' });
		expect(screen.getByRole('link', { name: 'Alien' })).toBeInTheDocument();
		expect(goto).not.toHaveBeenCalled();
	});

	it('leaves an open proposal open', async () => {
		state.page.params = { id: 'p2' };
		render(Layout, { data: data(), children });
		await screen.findByRole('button', { name: 'Waiting 2' });
		expect(screen.getByText('pane')).toBeInTheDocument();
		expect(goto).not.toHaveBeenCalled();
	});

	it('narrows the queue to the library a ?library= link names every time it is followed', async () => {
		render(Layout, { data: data('l1'), children });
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
