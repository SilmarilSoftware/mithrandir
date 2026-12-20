import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubApi, type Reply } from '#lib/testing/fetch.ts';
import LibraryInspiration from './LibraryInspiration.svelte';

const alien = { id: 'i1', title: 'Alien', year: 1979 };
const arrival = { id: 'i2', title: 'Arrival', year: 2016 };
const anthology = {
	id: 'o1',
	libraryId: 'l1',
	title: 'Alien Anthology',
	kind: 'collection',
	posters: [alien],
	itemCount: 4
};
const items = { status: 200, body: { items: [alien, arrival] } };
const outputs = { status: 200, body: { outputs: [anthology] } };
const props = () => ({ libraryId: 'l1', onsuggest: vi.fn() });

afterEach(() => vi.unstubAllGlobals());

describe('LibraryInspiration', () => {
	it('offers scoped posters as editable questions, without repeating the cover or starting a chat', async () => {
		const seen = stubApi({
			'GET /api/v1/libraries/l1/outputs': outputs,
			'GET /api/v1/libraries/l1/items': items
		});
		const p = props();
		render(LibraryInspiration, p);
		const collection = await screen.findByRole('button', { name: 'Explore Alien Anthology' });
		expect(collection.querySelector('img')).toHaveAttribute('src', '/api/v1/items/i1/poster?w=160');
		expect(screen.queryByRole('button', { name: 'Find more like Alien' })).toBeNull();
		await fireEvent.click(collection);
		expect(p.onsuggest).toHaveBeenCalledWith(
			'Which movies would fit in @[Alien Anthology](output:o1)?'
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Find more like Arrival' }));
		expect(p.onsuggest).toHaveBeenCalledWith('Find more movies like Arrival (2016).');
		expect(seen.map((r) => r.method)).toEqual(['GET', 'GET']);
	});

	it('changes the sample by day, keeping the last page full and small libraries intact', async () => {
		const seen = stubApi({
			'GET /api/v1/libraries/l1/outputs': outputs,
			'GET /api/v1/libraries/l1/items': items
		});
		const p = props();
		const today = () => new Date(2026, 0, 4, 23);
		const tomorrow = () => new Date(2026, 0, 5, 8);
		const offsets = () =>
			seen
				.filter((r) => r.url.includes('/items?'))
				.map((r) => {
					const query = new URL(r.url).searchParams;
					expect(query.get('limit')).toBe('12');
					return Number(query.get('offset'));
				});
		const view = render(LibraryInspiration, { ...p, itemCount: 17, now: today });
		await waitFor(() => expect(offsets()).toHaveLength(1));
		await view.rerender({ now: tomorrow });
		await waitFor(() => expect(offsets().sort()).toEqual([0, 5]));
		await view.rerender({ itemCount: 8 });
		await waitFor(() => expect(offsets()).toHaveLength(3));
		expect(offsets()[2]).toBe(0);
	});

	it('only suggests the exact demo mention and links individual titles to their details', async () => {
		stubApi({
			'GET /api/v1/libraries/l1/outputs': outputs,
			'GET /api/v1/libraries/l1/items': items
		});
		const p = props();
		const prompt = '@[Alien Anthology](output:o1) add the prequels';
		const view = render(LibraryInspiration, { ...p, demoPrompts: [prompt] });
		await fireEvent.click(await screen.findByRole('button', { name: 'Explore Alien Anthology' }));
		expect(p.onsuggest).toHaveBeenCalledWith(prompt);
		expect(screen.getByRole('link', { name: 'View Arrival' })).toHaveAttribute(
			'href',
			'/libraries/l1/items/i2'
		);
		await view.rerender({ demoPrompts: [] });
		expect(screen.queryByRole('button')).toBeNull();
	});

	it('keeps the selected library when an earlier request arrives last, even if titles fail to load', async () => {
		const previous = Promise.withResolvers<Reply>();
		const playlist = { ...anthology, libraryId: 'l2', kind: 'playlist', title: 'Comfort [TV]' };
		const seen = stubApi({
			'GET /api/v1/libraries/l1/outputs': () => previous.promise,
			'GET /api/v1/libraries/l1/items': items,
			'GET /api/v1/libraries/l2/outputs': { status: 200, body: { outputs: [playlist] } },
			'GET /api/v1/libraries/l2/items': { status: 404 }
		});
		const p = props();
		const view = render(LibraryInspiration, p);
		await waitFor(() => expect(seen).toHaveLength(2));
		await view.rerender({ libraryId: 'l2', mediaType: 'show' });
		const button = await screen.findByRole('button', { name: 'Explore Comfort [TV]' });
		previous.resolve(outputs);
		await fireEvent.click(button);
		expect(p.onsuggest).toHaveBeenCalledWith(
			'Which shows would fit in @[Comfort (TV)](output:o1)?'
		);
		await view.rerender({ disabled: true });
		expect(button).toBeDisabled();
		expect(screen.queryByText(anthology.title)).toBeNull();
	});

	it('shows nothing without visible titles and does not request an unselected library', async () => {
		const seen = stubApi({
			'GET /api/v1/libraries/l1/outputs': { status: 404 },
			'GET /api/v1/libraries/l1/items': { status: 200, body: { items: null } }
		});
		const view = render(LibraryInspiration, { ...props(), libraryId: '' });
		expect(seen).toHaveLength(0);
		await view.rerender({ libraryId: 'l1' });
		await waitFor(() => expect(seen).toHaveLength(2));
		expect(screen.queryByRole('region')).toBeNull();
	});
});
