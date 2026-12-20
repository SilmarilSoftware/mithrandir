import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import ItemList from './ItemList.svelte';
import { dropdownOptions } from '#lib/testing/dropdown.ts';

const items = (from: number, n: number) =>
	Array.from({ length: n }, (_, i) => ({
		id: `i${from + i}`,
		title: `Movie ${from + i}`,
		year: 1920,
		directors: ['Buster Keaton'],
		seasons: 0,
		inProposal: i === 0
	}));

const filters = { decades: [1920, 1960], genres: ['Comedy', 'Horror'] };
const query = { q: '', decade: 0, genre: '', collection: '', offset: 0 } as const;

describe('ItemList', () => {
	it('offers uncollected movies up front and groups filters without a scrolling strip', async () => {
		render(ItemList, {
			libraryId: 'l1',
			query: { ...query, q: 'movie', decade: 1920, offset: 50 },
			page: { items: items(50, 1), total: 51, offset: 50, limit: 50, filters }
		});
		expect(screen.getByRole('link', { name: 'Not in a collection' })).toHaveAttribute(
			'href',
			'/libraries/l1?q=movie&decade=1920&collection=none'
		);
		expect(screen.getByRole('status')).toHaveTextContent('51 movies matching “movie”');
		expect(screen.getByRole('link', { name: 'Clear search' })).toHaveAttribute(
			'href',
			'/libraries/l1?decade=1920'
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Filters (1)' }));
		const sheet = within(await screen.findByRole('dialog', { name: 'Filter movies' }));
		const decade = sheet.getByRole('combobox', { name: 'Decade' });
		const genre = sheet.getByRole('combobox', { name: 'Genre' });
		const status = sheet.getByRole('combobox', { name: 'Collection status' });
		expect(decade).toHaveTextContent('1920s');
		expect(genre).toHaveTextContent('All genres');
		expect(status).toHaveTextContent('All movies');
		expect(await dropdownOptions(status)).toEqual([
			'All movies',
			'In a collection',
			'Not in a collection'
		]);
		expect(await dropdownOptions(decade)).toEqual(['All decades', '1920s', '1960s']);
		expect(await dropdownOptions(genre)).toEqual(['All genres', 'Comedy', 'Horror']);
	});

	it('shows posters linking to each movie, with a badge on movies in a proposal', () => {
		render(ItemList, {
			libraryId: 'l1',
			query,
			page: { items: items(0, 2), total: 2, offset: 0, limit: 50, filters }
		});
		const grid = screen.getByRole('list', { name: 'Movies' });
		const first = within(grid).getByRole('link', { name: /Movie 0/ });
		expect(first).toHaveAttribute('href', '/libraries/l1/items/i0');
		expect(first).toHaveTextContent('1920 · Buster Keaton');
		expect(within(first).getByText('In a proposal')).toBeInTheDocument();
		expect(within(grid).getByRole('link', { name: /Movie 1/ })).not.toHaveTextContent(
			'In a proposal'
		);
		expect(screen.queryByRole('link', { name: 'Next' })).not.toBeInTheDocument();
	});

	it('offers filter chips and pages forward and back, keeping the search and filter', () => {
		render(ItemList, {
			libraryId: 'l1',
			query: { ...query, q: 'movie', genre: 'Comedy', offset: 50 },
			page: { items: items(50, 50), total: 120, offset: 50, limit: 50, filters }
		});
		const chips = screen.getByRole('navigation', { name: 'Filters' });
		expect(within(chips).getByRole('link', { name: 'Clear filters' })).toHaveAttribute(
			'href',
			'/libraries/l1?q=movie'
		);
		expect(within(chips).getByRole('link', { name: 'Remove Comedy' })).toHaveAttribute(
			'aria-current',
			'true'
		);
		expect(screen.getByText('51–100 of 120')).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Previous' })).toHaveAttribute(
			'href',
			'/libraries/l1?q=movie&genre=Comedy'
		);
		expect(screen.getByRole('link', { name: 'Next' })).toHaveAttribute(
			'href',
			'/libraries/l1?q=movie&genre=Comedy&offset=100'
		);
		expect(screen.getByRole('searchbox', { name: 'Search titles' })).toHaveValue('movie');
	});

	it('says when nothing matches', () => {
		const empty = { items: [], total: 0, offset: 0, limit: 50, filters };
		render(ItemList, { libraryId: 'l1', query: { ...query, q: 'zzz' }, page: empty });
		expect(screen.getByText('No titles match “zzz”.')).toBeInTheDocument();
	});

	it('says when a filter matches nothing', () => {
		const empty = { items: [], total: 0, offset: 0, limit: 50, filters };
		render(ItemList, { libraryId: 'l1', query: { ...query, collection: 'in' }, page: empty });
		expect(screen.getByText('No movies match this filter.')).toBeInTheDocument();
	});

	it('speaks of shows in a TV library, with their seasons', async () => {
		const show = {
			id: 's1',
			title: 'Harbor Patrol',
			year: 1990,
			directors: [],
			seasons: 4,
			inProposal: false
		};
		render(ItemList, {
			libraryId: 'l2',
			mediaType: 'show',
			query: { ...query, q: 'harbor' },
			page: { items: [show], total: 1, offset: 0, limit: 50, filters }
		});
		expect(screen.getByRole('status')).toHaveTextContent('1 show matching “harbor”');
		const grid = screen.getByRole('list', { name: 'Shows' });
		expect(within(grid).getByRole('link', { name: /Harbor Patrol/ })).toHaveTextContent(
			'1990 · 4 seasons'
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Filters' }));
		const sheet = within(await screen.findByRole('dialog', { name: 'Filter shows' }));
		expect(sheet.getByRole('combobox', { name: 'Collection status' })).toHaveTextContent(
			'All shows'
		);
	});

	it('says when a TV library has no shows', () => {
		const empty = { items: [], total: 0, offset: 0, limit: 50, filters };
		render(ItemList, { libraryId: 'l2', mediaType: 'show', query, page: empty });
		expect(screen.getByText('This library has no shows yet.')).toBeInTheDocument();
	});
});
