import { describe, expect, it } from 'vitest';
import { fullTime, relativeTime, roughDuration, timeLeft } from './time';

describe('relativeTime', () => {
	const now = new Date('2026-11-26T12:00:00Z');
	const ago = (seconds: number) => new Date(now.getTime() - seconds * 1000);

	it.each([
		[0, 'just now'],
		[30, 'just now'],
		[60, '1 minute ago'],
		[2 * 60, '2 minutes ago'],
		[59 * 60, '59 minutes ago'],
		[60 * 60, '1 hour ago'],
		[5 * 3600, '5 hours ago'],
		[24 * 3600, 'yesterday'],
		[3 * 86400, '3 days ago'],
		[45 * 86400, 'last month'],
		[400 * 86400, 'last year'],
		[-5 * 60, 'in 5 minutes']
	])('%i seconds before now reads "%s"', (seconds, want) => {
		expect(relativeTime(ago(seconds), now)).toBe(want);
	});

	it('takes the API timestamp string as it comes', () => {
		expect(relativeTime('2026-11-26T11:58:00Z', now)).toBe('2 minutes ago');
	});

	it('says nothing for a missing or broken time', () => {
		expect(relativeTime('', now)).toBe('');
		expect(relativeTime('not a time', now)).toBe('');
	});
});

describe('fullTime', () => {
	it('spells out the date and time', () => {
		expect(fullTime('2026-11-26T11:58:00Z', 'UTC')).toBe('Nov 26, 2026, 11:58 AM');
	});
});

describe('timeLeft', () => {
	it('rounds to the largest unit that reads well', () => {
		expect(timeLeft(30)).toBe('less than a minute left');
		expect(timeLeft(60)).toBe('about 1 minute left');
		expect(timeLeft(12 * 60 + 20)).toBe('about 12 minutes left');
		expect(timeLeft(89 * 60)).toBe('about 89 minutes left');
		expect(timeLeft(2 * 3600 + 600)).toBe('about 2 hours left');
		expect(timeLeft(3 * 86400)).toBe('about 3 days left');
	});

	it('says nothing without an estimate', () => {
		expect(timeLeft(undefined)).toBe('');
		expect(timeLeft(0)).toBe('');
		expect(roughDuration(-5)).toBe('');
	});
});
