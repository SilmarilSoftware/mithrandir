import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import PosterStack from './PosterStack.svelte';

const films = [
	'The General',
	'Sherlock Jr.',
	'Steamboat Bill, Jr.',
	'Our Hospitality',
	'Seven Chances'
].map((title, i) => ({ id: `item-${i}`, title }));

describe('PosterStack', () => {
	it('fans out the first posters and counts the rest', () => {
		const { container } = render(PosterStack, { items: films, max: 3 });
		const stack = screen.getByRole('img', {
			name: 'The General, Sherlock Jr., Steamboat Bill, Jr. and 2 more'
		});
		expect(stack.querySelectorAll('img')).toHaveLength(3);
		expect(container.querySelector('img')?.getAttribute('src')).toBe(
			'/api/v1/items/item-0/poster?w=160'
		);
		expect(stack).toHaveTextContent('+2');
	});

	it('shows every poster when they fit', () => {
		render(PosterStack, { items: films.slice(0, 2) });
		const stack = screen.getByRole('img', { name: 'The General and Sherlock Jr.' });
		expect(stack.querySelectorAll('img')).toHaveLength(2);
		expect(stack).not.toHaveTextContent('+');
	});

	it('counts the rest from the total when it has only the first posters, drawn small', () => {
		render(PosterStack, { items: films.slice(0, 2), total: 9, size: 'sm' });
		const stack = screen.getByRole('img', { name: 'The General, Sherlock Jr. and 7 more' });
		expect(stack).toHaveTextContent('+7');
		expect(stack.firstElementChild).toHaveClass('w-8');
	});

	it('draws an empty frame for no films', () => {
		render(PosterStack, { items: [] });
		expect(screen.getByRole('img', { name: 'No films' })).toBeInTheDocument();
	});
});
