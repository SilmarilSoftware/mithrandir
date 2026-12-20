import { describe, expect, it } from 'vitest';
import { capitalized, countOf, counted, countsOf, nouns } from './nouns';

describe('nouns', () => {
	it('speaks of movies in a movie library and shows in a TV library', () => {
		expect(nouns('movie')).toEqual({ one: 'movie', many: 'movies' });
		expect(nouns('show')).toEqual({ one: 'show', many: 'shows' });
		expect(nouns('artist')).toEqual({ one: 'item', many: 'items' });
		expect(nouns(undefined)).toEqual({ one: 'movie', many: 'movies' });
	});

	it('counts in the library’s words', () => {
		expect(countOf(21, 'movie')).toBe('21 movies');
		expect(countOf(1, 'movie')).toBe('1 movie');
		expect(countOf(1, 'show')).toBe('1 show');
		expect(countOf(0, 'show')).toBe('0 shows');
		expect(counted(1, 'season')).toBe('1 season');
		expect(counted(4, 'season')).toBe('4 seasons');
	});

	it('adds up several libraries, each type in its own words', () => {
		const lib = (mediaType: string, itemCount: number) => ({ mediaType, itemCount });
		expect(countsOf([lib('movie', 38), lib('movie', 3)])).toBe('41 movies');
		expect(countsOf([lib('movie', 38), lib('show', 9), lib('movie', 3)])).toBe(
			'41 movies and 9 shows'
		);
		expect(countsOf([lib('show', 1)])).toBe('1 show');
	});

	it('capitalizes a word for a label', () => {
		expect(capitalized(nouns('show').many)).toBe('Shows');
	});
});
