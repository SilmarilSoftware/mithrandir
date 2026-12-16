import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import ItemFacts from './ItemFacts.svelte';

const item = {
	id: 'i1',
	libraryId: 'l1',
	mediaType: 'movie',
	seasons: 0,
	episodes: 0,
	ratingKey: '101',
	title: 'Sherlock Jr.',
	year: 1924,
	directors: ['Buster Keaton'],
	genres: ['Comedy', 'Action'],
	cast: null,
	collections: [],
	guids: ['imdb://tt0015324'],
	proposals: []
};

describe('ItemFacts', () => {
	it('lists the facts the item has and leaves out empty ones', () => {
		render(ItemFacts, { item });
		expect(screen.getByText('Directors').nextElementSibling).toHaveTextContent('Buster Keaton');
		expect(screen.getByText('Genres').nextElementSibling).toHaveTextContent('Comedy, Action');
		expect(screen.queryByText('Cast')).not.toBeInTheDocument();
		expect(screen.queryByText('Collections')).not.toBeInTheDocument();
		expect(screen.queryByText('Proposals')).not.toBeInTheDocument();
	});

	it('links the proposals the item is in, with their state', () => {
		render(ItemFacts, {
			item: {
				...item,
				collections: ['Silent Classics'],
				proposals: [{ id: 'p1', title: 'Buster Keaton Comedies', state: 'staged' as const }]
			}
		});
		expect(screen.getByText('Collections').nextElementSibling).toHaveTextContent('Silent Classics');
		const proposal = within(screen.getByRole('list', { name: 'Proposals' })).getByRole('listitem');
		expect(within(proposal).getByRole('link', { name: 'Buster Keaton Comedies' })).toHaveAttribute(
			'href',
			'/review/p1'
		);
		expect(proposal).toHaveTextContent('Staged');
	});

	it('renders nothing when the item has no facts', () => {
		const { container } = render(ItemFacts, {
			item: { ...item, directors: null, genres: null }
		});
		expect(container.querySelector('dl')).toBeNull();
	});
});
