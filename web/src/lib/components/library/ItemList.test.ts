import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import ItemList from './ItemList.svelte';

const items = (from: number, n: number) =>
	Array.from({ length: n }, (_, i) => ({
		id: `i${from + i}`,
		title: `Movie ${from + i}`,
		year: 1920,
		directors: ['Buster Keaton'],
		inProposal: i === 0
	}));

const filters = { decades: [1920], genres: ['Comedy'] };
const query = { q: '', decade: 0, genre: '', collection: '', offset: 0 } as const;

describe('ItemList', () => {
	it('shows posters linking to each film, with a badge on films in a proposal', () => {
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
		expect(
			within(chips)
				.getAllByRole('link')
				.map((a) => a.textContent?.trim())
		).toEqual(['All films', 'Collections', '1920s', 'Comedy', 'Not in a collection']);
		expect(within(chips).getByRole('link', { name: 'Comedy' })).toHaveAttribute(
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
		expect(screen.getByText('No films match this filter.')).toBeInTheDocument();
	});
});
