import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import ItemList from './ItemList.svelte';

const items = (from: number, n: number) =>
	Array.from({ length: n }, (_, i) => ({
		id: `i${from + i}`,
		title: `Movie ${from + i}`,
		year: 1920
	}));

describe('ItemList', () => {
	it('links each item and pages forward and back, keeping the search', () => {
		render(ItemList, {
			libraryId: 'l1',
			q: 'movie',
			page: { items: items(50, 50), total: 120, offset: 50, limit: 50 }
		});
		expect(screen.getByRole('link', { name: /^Movie 50\s\(1920\)$/ })).toHaveAttribute(
			'href',
			'/libraries/l1/items/i50'
		);
		expect(screen.getByText('51–100 of 120')).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Previous' })).toHaveAttribute(
			'href',
			'/libraries/l1?offset=0&q=movie'
		);
		expect(screen.getByRole('link', { name: 'Next' })).toHaveAttribute(
			'href',
			'/libraries/l1?offset=100&q=movie'
		);
		expect(screen.getByRole('searchbox', { name: 'Search titles' })).toHaveValue('movie');
	});

	it('has no paging on a single page and says when nothing matches', () => {
		render(ItemList, {
			libraryId: 'l1',
			q: 'zzz',
			page: { items: [], total: 0, offset: 0, limit: 50 }
		});
		expect(screen.getByText('No titles match “zzz”.')).toBeInTheDocument();
		expect(screen.queryByRole('navigation', { name: 'Pages' })).not.toBeInTheDocument();
	});
});
