import { fireEvent, render } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import Poster from './Poster.svelte';

describe('Poster', () => {
	it('loads the poster from Mithrandir, never from Plex', () => {
		const { container } = render(Poster, { itemId: 'item-1', title: 'The General' });
		const img = container.querySelector('img');
		expect(img?.getAttribute('src')).toBe('/api/v1/items/item-1/poster?w=320');
		expect(img?.getAttribute('srcset')).toContain('/api/v1/items/item-1/poster?w=480 480w');
		expect(container.textContent).toContain('TG');
	});

	it('keeps the title tile when the poster cannot load', async () => {
		const { container } = render(Poster, { itemId: 'item-1', title: 'The General' });
		await fireEvent.error(container.querySelector('img')!);
		expect(container.querySelector('img')).toBeNull();
		expect(container.textContent).toContain('TG');
	});

	it('hides the title tile once the poster loads', async () => {
		const { container } = render(Poster, { itemId: 'item-1', title: 'The General' });
		await fireEvent.load(container.querySelector('img')!);
		expect(container.textContent).not.toContain('TG');
	});
});
