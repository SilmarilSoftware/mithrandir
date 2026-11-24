import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import ItemFacts from './ItemFacts.svelte';

const item = {
	id: 'i1',
	libraryId: 'l1',
	ratingKey: '101',
	title: 'Sherlock Jr.',
	year: 1924,
	directors: ['Buster Keaton'],
	genres: ['Comedy', 'Action'],
	cast: null,
	collections: [],
	guids: ['imdb://tt0015324']
};

describe('ItemFacts', () => {
	it('lists the facts the item has and leaves out empty ones', () => {
		render(ItemFacts, { item });
		expect(screen.getByText('Directors').nextElementSibling).toHaveTextContent('Buster Keaton');
		expect(screen.getByText('Genres').nextElementSibling).toHaveTextContent('Comedy, Action');
		expect(screen.getByText('External IDs')).toBeInTheDocument();
		expect(screen.queryByText('Cast')).not.toBeInTheDocument();
		expect(screen.queryByText('Collections')).not.toBeInTheDocument();
	});

	it('renders nothing when the item has no facts', () => {
		const { container } = render(ItemFacts, {
			item: { ...item, directors: null, genres: null, guids: null }
		});
		expect(container.querySelector('dl')).toBeNull();
	});
});
