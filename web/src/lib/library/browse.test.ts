import { describe, expect, it } from 'vitest';
import { browseHref, filterChips, parseBrowse } from './browse';

describe('parseBrowse', () => {
	it('reads the query and drops values the API refuses', () => {
		expect(parseBrowse(new URLSearchParams('q=keaton&decade=1920&offset=50'))).toEqual({
			q: 'keaton',
			decade: 1920,
			genre: '',
			collection: '',
			offset: 50
		});
		expect(parseBrowse(new URLSearchParams('decade=1925&collection=some&offset=-5'))).toEqual({
			q: '',
			decade: 0,
			genre: '',
			collection: '',
			offset: 0
		});
	});
});

describe('browseHref', () => {
	it('leaves out unset values', () => {
		expect(browseHref('/libraries/l1', {})).toBe('/libraries/l1');
		expect(browseHref('/libraries/l1', { q: 'dr.', genre: 'Science Fiction', offset: 50 })).toBe(
			'/libraries/l1?q=dr.&genre=Science+Fiction&offset=50'
		);
	});
});

describe('filterChips', () => {
	const filters = { decades: [1920, 1960], genres: ['Comedy', 'Horror'] };
	const base = { q: '', decade: 0, genre: '', collection: '', offset: 0 } as const;

	it('offers every decade and genre between Collections and Not in a collection', () => {
		const chips = filterChips('/libraries/l1', base, filters);
		expect(chips.map((c) => c.label)).toEqual([
			'All films',
			'Collections',
			'1920s',
			'1960s',
			'Comedy',
			'Horror',
			'Not in a collection'
		]);
		expect(chips.filter((c) => c.current).map((c) => c.label)).toEqual(['All films']);
		expect(chips[1].href).toBe('/libraries/l1?collection=in');
	});

	it('marks the picked chip and keeps the search but not the page', () => {
		const chips = filterChips(
			'/libraries/l1',
			{ ...base, q: 'the', genre: 'Horror', offset: 50 },
			filters
		);
		expect(chips.filter((c) => c.current).map((c) => c.label)).toEqual(['Horror']);
		expect(chips.find((c) => c.label === '1960s')?.href).toBe('/libraries/l1?q=the&decade=1960');
		expect(chips[0].href).toBe('/libraries/l1?q=the');
	});
});
