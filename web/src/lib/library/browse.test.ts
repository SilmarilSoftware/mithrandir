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
	const base = { q: 'the', decade: 1920, genre: 'Horror', collection: 'none', offset: 50 } as const;

	it('removes one choice at a time and keeps the search but not the page', () => {
		const chips = filterChips('/films', base);
		expect(chips.map((c) => c.href)).toEqual([
			'/films?q=the&decade=1920&genre=Horror',
			'/films?q=the&genre=Horror&collection=none',
			'/films?q=the&decade=1920&collection=none'
		]);
	});

	it('distinguishes both collection choices and offers uncollected films by default', () => {
		const first = (collection: '' | 'in' | 'none') =>
			filterChips('/films', { ...base, collection })[0];
		expect(first('in').label).toBe('In a collection');
		expect(first('none').current).toBe(true);
		expect(first('')).toEqual({
			label: 'Not in a collection',
			href: '/films?q=the&decade=1920&genre=Horror&collection=none',
			current: false
		});
	});
});
