import { describe, expect, it } from 'vitest';
import {
	collectionMeta,
	collectionsHref,
	countKinds,
	countLine,
	filterCollections,
	pickedLibrary,
	sortCollections
} from './collections';

const row = (title: string, libraryId: string, kind: 'collection' | 'playlist') => ({
	title,
	libraryId,
	kind
});

const rows = [
	row('Star Trek', 'movies', 'collection'),
	row('Studio Ghibli', 'anime', 'collection'),
	row('Rainy Sunday', 'movies', 'playlist')
];

const titles = (rs: { title: string }[]) => rs.map((r) => r.title);

describe('filterCollections', () => {
	it('keeps everything with no filter', () => {
		expect(titles(filterCollections(rows, { library: '', kind: '', q: '' }))).toEqual([
			'Star Trek',
			'Studio Ghibli',
			'Rainy Sunday'
		]);
	});

	it('narrows to one library', () => {
		expect(titles(filterCollections(rows, { library: 'movies', kind: '', q: '' }))).toEqual([
			'Star Trek',
			'Rainy Sunday'
		]);
	});

	it('narrows to one kind', () => {
		expect(titles(filterCollections(rows, { library: '', kind: 'playlist', q: '' }))).toEqual([
			'Rainy Sunday'
		]);
	});

	it('searches titles ignoring case and spaces around the query', () => {
		expect(titles(filterCollections(rows, { library: '', kind: '', q: '  STU ' }))).toEqual([
			'Studio Ghibli'
		]);
	});

	it('combines the filters', () => {
		expect(filterCollections(rows, { library: 'anime', kind: 'collection', q: 'trek' })).toEqual(
			[]
		);
	});
});

describe('sortCollections', () => {
	const set = [
		{ title: 'The Wizard', itemCount: 8 },
		{ title: 'An Adventure 10', itemCount: 4 },
		{ title: 'adventure 2', itemCount: 4 }
	];

	it('sorts titles naturally, ignoring leading articles, without reordering the source', () => {
		expect(sortCollections(set, 'title')).toEqual([set[2], set[1], set[0]]);
		expect(sortCollections(set, 'title-desc')).toEqual(set);
		expect(set[0].title).toBe('The Wizard');
	});

	it('uses ascending title order for equal sizes in either direction', () => {
		expect(sortCollections(set, 'most')).toEqual([set[0], set[2], set[1]]);
		expect(sortCollections(set, 'fewest')).toEqual([set[2], set[1], set[0]]);
	});
});

describe('countKinds', () => {
	it('keeps every tab visible, even when one has no matches', () => {
		expect(countKinds(rows.slice(0, 2))).toEqual([
			{ value: '', label: 'All', count: 2 },
			{ value: 'collection', label: 'Collections', count: 2 },
			{ value: 'playlist', label: 'Playlists', count: 0 }
		]);
	});
});

describe('countLine', () => {
	it('names both kinds when showing all', () => {
		expect(countLine(rows, '')).toBe('2 collections and 1 playlist');
		expect(countLine([], '')).toBe('0 collections and 0 playlists');
	});

	it('names only the kind a filter shows', () => {
		expect(countLine(rows.slice(0, 1), 'collection')).toBe('1 collection');
		expect(countLine([], 'playlist')).toBe('0 playlists');
	});
});

describe('collectionMeta', () => {
	const star = {
		kind: 'collection' as const,
		itemCount: 13,
		libraryTitle: 'Movies',
		mediaType: 'movie'
	};

	it('names the library only when asked', () => {
		expect(collectionMeta(star, true)).toBe('Collection · 13 movies · Movies');
		expect(collectionMeta({ ...star, kind: 'playlist', itemCount: 1 }, false)).toBe(
			'Playlist · 1 movie'
		);
	});

	it('counts shows in a TV library', () => {
		expect(collectionMeta({ ...star, itemCount: 2, mediaType: 'show' }, false)).toBe(
			'Collection · 2 shows'
		);
	});
});

describe('pickedLibrary', () => {
	const libs = [{ id: 'movies' }, { id: 'anime' }];

	it('takes a library the page offers', () => {
		expect(pickedLibrary(libs, 'anime')).toBe('anime');
	});

	it('falls back to every library for anything else', () => {
		expect(pickedLibrary(libs, 'gone')).toBe('');
		expect(pickedLibrary(libs, null)).toBe('');
	});
});

describe('collectionsHref', () => {
	it('links to one library or to all', () => {
		expect(collectionsHref('/collections', 'l 1')).toBe('/collections?library=l%201');
		expect(collectionsHref('/collections', '')).toBe('/collections');
	});
});
