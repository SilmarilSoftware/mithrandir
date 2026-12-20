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
	it('fans out the first posters and names the rest only for screen readers', () => {
		const { container } = render(PosterStack, { items: films, max: 3 });
		const stack = screen.getByRole('img', {
			name: 'The General, Sherlock Jr., Steamboat Bill, Jr. and 2 more'
		});
		expect(stack.querySelectorAll('img')).toHaveLength(3);
		expect(container.querySelector('img')?.getAttribute('src')).toBe(
			'/api/v1/items/item-0/poster?w=160'
		);
		expect(stack).not.toHaveTextContent('+');
		expect(stack.children).toHaveLength(3);
	});

	it('shows every poster when they fit', () => {
		render(PosterStack, { items: films.slice(0, 2) });
		const stack = screen.getByRole('img', { name: 'The General and Sherlock Jr.' });
		expect(stack.querySelectorAll('img')).toHaveLength(2);
		expect(stack).not.toHaveTextContent('+');
	});

	it('is as wide as max posters however many movies it has', () => {
		for (const n of [0, 1, 2, 3, 6]) {
			const { container, unmount } = render(PosterStack, { items: films.slice(0, n), max: 3 });
			const slots = [...container.querySelector('[role="img"]')!.children];
			expect(slots).toHaveLength(3);
			expect(slots.every((s) => s.matches('.w-12'))).toBe(true);
			unmount();
		}
	});

	it('names the rest from the total when it has only the first posters, drawn small', () => {
		render(PosterStack, { items: films.slice(0, 2), total: 9, size: 'sm' });
		const stack = screen.getByRole('img', { name: 'The General, Sherlock Jr. and 7 more' });
		expect(stack).not.toHaveTextContent('+');
		expect(stack.children).toHaveLength(4);
		expect(stack.firstElementChild).toHaveClass('w-8');
	});

	it('draws large posters for a cover', () => {
		render(PosterStack, { items: films, max: 3, size: 'lg' });
		const stack = screen.getByRole('img', { name: /and 2 more$/ });
		expect([...stack.children].every((s) => s.matches('.w-14'))).toBe(true);
	});

	it('brings the centre poster forward in a three-poster gallery fan', () => {
		render(PosterStack, { items: films, max: 3, size: 'gallery' });
		const stack = screen.getByRole('img');
		expect(stack.querySelectorAll('img')).toHaveLength(3);
		const layers = [...stack.children].map((p) => Number((p as HTMLElement).style.zIndex));
		expect(layers[1]).toBeGreaterThan(layers[0]);
		expect(layers[1]).toBeGreaterThan(layers[2]);
	});

	it('draws an empty frame for no movies', () => {
		render(PosterStack, { items: [] });
		expect(screen.getByRole('img', { name: 'No titles' })).toBeInTheDocument();
	});
});
