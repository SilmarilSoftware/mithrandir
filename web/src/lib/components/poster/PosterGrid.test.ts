import { render, screen, within } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import { describe, expect, it } from 'vitest';
import PosterGrid from './PosterGrid.svelte';

const films = [
	{
		id: 'item-1',
		title: 'The General',
		year: 1926,
		directors: ['Buster Keaton', 'Clyde Bruckman']
	},
	{ id: 'item-2', title: 'Untitled reel', year: 0 }
];

describe('PosterGrid', () => {
	it('shows each movie with its poster, title, year and director', () => {
		render(PosterGrid, { items: films });
		const list = screen.getByRole('list', { name: 'Titles' });
		const general = within(list).getByRole('listitem', { name: 'The General' });
		expect(general.querySelector('img')?.getAttribute('src')).toBe(
			'/api/v1/items/item-1/poster?w=320'
		);
		expect(general).toHaveTextContent('1926');
		expect(general).toHaveTextContent('Buster Keaton, Clyde Bruckman');
		const untitled = within(list).getByRole('listitem', { name: 'Untitled reel' });
		expect(untitled).not.toHaveTextContent('0');
	});

	it('shows a show’s seasons in place of directors', () => {
		const shows = [
			{ id: 'item-3', title: 'Harbor Patrol', year: 1990, directors: [], seasons: 4 },
			{ id: 'item-4', title: 'Low Tide', year: 2001, seasons: 1 }
		];
		render(PosterGrid, { items: shows, label: 'Shows' });
		const list = screen.getByRole('list', { name: 'Shows' });
		expect(within(list).getByRole('listitem', { name: 'Harbor Patrol' })).toHaveTextContent(
			'1990 · 4 seasons'
		);
		expect(within(list).getByRole('listitem', { name: 'Low Tide' })).toHaveTextContent(
			'2001 · 1 season'
		);
	});

	it('links each movie when given a link', () => {
		render(PosterGrid, { items: films, href: (f) => `/movies/${f.id}`, label: 'Keaton' });
		const list = screen.getByRole('list', { name: 'Keaton' });
		expect(within(list).getByRole('link', { name: /The General/ })).toHaveAttribute(
			'href',
			'/movies/item-1'
		);
	});

	it('renders per-movie extras such as a remove button', () => {
		const extra = createRawSnippet((film: () => { title: string }) => ({
			render: () => `<button>Remove ${film().title}</button>`
		}));
		render(PosterGrid, { items: films, extra });
		expect(screen.getByRole('button', { name: 'Remove The General' })).toBeInTheDocument();
	});

	it("lays a badge over the poster, inside the movie's link", () => {
		const badge = createRawSnippet((film: () => { year?: number }) => ({
			render: () => `<span>${film().year === 1926 ? 'In a proposal' : ''}</span>`
		}));
		render(PosterGrid, { items: films, href: (f) => `/movies/${f.id}`, badge });
		const link = screen.getByRole('link', { name: /The General/ });
		expect(within(link).getByText('In a proposal')).toBeInTheDocument();
	});
});
