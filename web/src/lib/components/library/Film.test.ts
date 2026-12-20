import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
import { stubApi } from '#lib/testing/fetch.ts';
import Film from './Film.svelte';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

afterEach(() => {
	vi.unstubAllGlobals();
	vi.mocked(goto).mockClear();
});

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

	it('shows a show’s seasons and episodes and offers chat about the show', () => {
		const show = {
			...item,
			title: 'Harbor Patrol',
			year: 1990,
			mediaType: 'show',
			seasons: 4,
			episodes: 1
		};
		render(Film, { item: show });
		expect(screen.getByRole('article', { name: 'Harbor Patrol' })).toHaveTextContent(
			'1990 · 4 seasons · 1 episode'
		);
		expect(screen.getByRole('button', { name: 'Chat about this show' })).toBeEnabled();
	});

	it('starts a chat seeded with the movie and opens it with a suggestion', async () => {
		const seen = stubApi({
			'POST /api/v1/libraries/l1/conversations': {
				status: 201,
				body: { id: 'c9', libraryId: 'l1' }
			}
		});
		render(Film, { item });
		await fireEvent.click(screen.getByRole('button', { name: 'Chat about this movie' }));
		await vi.waitFor(() => expect(goto).toHaveBeenCalledWith('/chat/c9?prompt=More%20like%20this'));
		expect(seen).toHaveLength(1);
		expect(await seen[0].json()).toEqual({ seedItemId: 'i1' });
	});

	it('says so when the chat cannot start', async () => {
		stubApi({
			'POST /api/v1/libraries/l1/conversations': {
				status: 404,
				body: { title: 'Not Found', status: 404, detail: 'no such library or item' }
			}
		});
		render(Film, { item });
		await fireEvent.click(screen.getByRole('button', { name: 'Chat about this movie' }));
		expect(await screen.findByText(/no such library or item/)).toBeInTheDocument();
		expect(goto).not.toHaveBeenCalled();
		expect(screen.getByRole('button', { name: 'Chat about this movie' })).toBeEnabled();
	});
});
