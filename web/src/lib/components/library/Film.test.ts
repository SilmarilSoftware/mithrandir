import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import Film from './Film.svelte';

const item = {
	id: 'i1',
	libraryId: 'l1',
	ratingKey: '101',
	title: 'Sherlock Jr.',
	year: 1924,
	directors: ['Buster Keaton'],
	genres: ['Comedy'],
	cast: [],
	collections: [],
	guids: [],
	proposals: []
};

describe('Film', () => {
	it('shows a large poster beside the title, year and facts', () => {
		render(Film, { item });
		const film = screen.getByRole('article', { name: 'Sherlock Jr.' });
		expect(screen.getByRole('heading', { name: 'Sherlock Jr.' })).toBeInTheDocument();
		expect(film).toHaveTextContent('1924');
		expect(film.querySelector('img')?.getAttribute('src')).toBe('/api/v1/items/i1/poster?w=320');
		expect(screen.getByText('Directors').nextElementSibling).toHaveTextContent('Buster Keaton');
	});

	it('leaves out an unknown year', () => {
		render(Film, { item: { ...item, year: 0 } });
		expect(screen.getByRole('article')).not.toHaveTextContent('0');
	});
});
