import { describe, expect, it } from 'vitest';
import {
	bucketName,
	count,
	duration,
	foldSeries,
	niceMax,
	percent,
	plural,
	size,
	when
} from './format.ts';

describe('usage formats', () => {
	it('counts in full under 10,000 and compact above', () => {
		expect([0, 1284, 9999, 12_900, 4_200_000].map(count)).toEqual([
			'0',
			'1,284',
			'9,999',
			'12.9K',
			'4.2M'
		]);
	});

	it('sizes in KB, MB and GB', () => {
		expect([1536, 2_500_000, 3_100_000_000].map(size)).toEqual(['2 KB', '2.5 MB', '3.1 GB']);
	});

	it('names daily and weekly buckets', () => {
		expect(bucketName('2026-11-23T12:00:00Z', 1)).toBe('Nov 23');
		expect(bucketName('2026-11-17T12:00:00Z', 7)).toBe('Week of Nov 17');
	});

	it('tops a scale at a whole number with a whole half', () => {
		expect([0, 1, 3, 10, 12, 95, 1234, 15_000].map(niceMax)).toEqual([
			2, 2, 4, 10, 20, 100, 2000, 20_000
		]);
	});

	it('folds series past the fourth into Other, keeping their order', () => {
		const s = (name: string, v: number) => ({ name, values: [v, v * 2] });
		const four = [s('a', 1), s('b', 2), s('c', 3), s('d', 4)];
		expect(foldSeries(four)).toEqual(four);
		expect(foldSeries([...four, s('e', 5), s('f', 6)])).toEqual([
			...four,
			{ name: 'Other', values: [11, 22] }
		]);
	});

	it('says how long a wait was', () => {
		expect([800, 9_950, 12_400, 65_000, 3_600_000].map(duration)).toEqual([
			'0.8 s',
			'9.9 s',
			'12 s',
			'1 min 5 s',
			'60 min 0 s'
		]);
	});

	it('gives a whole percentage, or a dash of nothing', () => {
		expect([percent(1, 3), percent(2, 3), percent(0, 0)]).toEqual(['33%', '67%', '–']);
	});

	it('names a count with its noun, one or many', () => {
		expect([plural(1, 'library', 'libraries'), plural(3, 'film'), plural(12_400, 'film')]).toEqual([
			'1 library',
			'3 films',
			'12.4K films'
		]);
	});

	it('gives a moment as a day and a time', () => {
		expect(when('2026-11-23T12:00:00Z')).toMatch(/^Nov 2[234], \d{1,2}:\d{2} [AP]M$/);
	});
});
