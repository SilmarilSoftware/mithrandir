import { describe, expect, it } from 'vitest';
import { groupConversations, libraryLine } from './conversations';

const conv = (id: string, updatedAt: Date) => ({
	id,
	libraryId: 'l1',
	libraryTitle: 'Movies',
	title: id,
	createdAt: updatedAt.toISOString(),
	updatedAt: updatedAt.toISOString()
});

describe('groupConversations', () => {
	const now = new Date(2026, 10, 26, 15, 0);

	it('splits at the start of the local day and keeps the order', () => {
		const list = [
			conv('a', new Date(2026, 10, 26, 14, 0)),
			conv('b', new Date(2026, 10, 26, 0, 0)),
			conv('c', new Date(2026, 10, 25, 23, 59)),
			conv('d', new Date(2026, 9, 1))
		];
		const groups = groupConversations(list, now);
		expect(groups.map((g) => [g.label, g.conversations.map((c) => c.id)])).toEqual([
			['Today', ['a', 'b']],
			['Earlier', ['c', 'd']]
		]);
	});

	it('drops an empty group', () => {
		expect(
			groupConversations([conv('c', new Date(2026, 10, 20))], now).map((g) => g.label)
		).toEqual(['Earlier']);
		expect(groupConversations([], now)).toEqual([]);
	});
});

describe('libraryLine', () => {
	it('names the library and counts its movies, shows or items', () => {
		expect(libraryLine({ title: 'Movies', itemCount: 21, mediaType: 'movie' })).toBe(
			'Movies · 21 movies'
		);
		expect(libraryLine({ title: 'Shorts', itemCount: 1, mediaType: 'movie' })).toBe(
			'Shorts · 1 movie'
		);
		expect(libraryLine({ title: 'TV', itemCount: 3, mediaType: 'show' })).toBe('TV · 3 shows');
		expect(libraryLine({ title: 'Music', itemCount: 0, mediaType: 'artist' })).toBe(
			'Music · 0 items'
		);
	});

	it('takes the library’s name with its server when one is given', () => {
		expect(
			libraryLine({ title: 'Movies', itemCount: 21, mediaType: 'movie' }, 'Movies · JVision')
		).toBe('Movies · JVision · 21 movies');
	});
});
