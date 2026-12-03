import { describe, expect, it } from 'vitest';
import {
	encodeMentions,
	insertMention,
	matchMentions,
	mentionQuery,
	plainMentions,
	splitMentions
} from './mentions';

describe('mentionQuery', () => {
	it.each([
		['@', 1, { start: 0, query: '' }],
		['more for my @Amer', 17, { start: 12, query: 'Amer' }],
		['more for my @America Fi', 23, { start: 12, query: 'America Fi' }],
		['(@Space', 7, { start: 1, query: 'Space' }]
	])('finds the mention in %j', (text, caret, want) => {
		expect(mentionQuery(text, caret)).toEqual(want);
	});

	it.each([
		['no at sign', 10],
		['mail me@home', 12],
		['@ space first', 7],
		['@two\nlines', 11],
		['@' + 'x'.repeat(61), 62]
	])('finds none in %j', (text, caret) => {
		expect(mentionQuery(text, caret)).toBeNull();
	});
});

describe('insertMention', () => {
	it('replaces the typed query and puts the caret after a space', () => {
		expect(insertMention('more for @Ame collection', 9, 13, 'America First')).toEqual({
			text: 'more for @America First collection',
			caret: 24
		});
	});

	it('drops square brackets from the title', () => {
		expect(insertMention('@x', 0, 2, 'Best [of] 2024').text).toBe('@Best (of) 2024 ');
	});
});

describe('matchMentions', () => {
	const all = [{ title: 'Star Wars Saga' }, { title: 'Wars at sea' }, { title: 'Comedy' }];

	it('puts titles that start with the query first', () => {
		expect(matchMentions(all, 'war').map((o) => o.title)).toEqual([
			'Wars at sea',
			'Star Wars Saga'
		]);
	});

	it('offers everything for an empty query', () => {
		expect(matchMentions(all, '')).toHaveLength(3);
	});
});

describe('encodeMentions', () => {
	it('writes picked mentions with their IDs and leaves other text alone', () => {
		const picked = [
			{ id: 'o1', title: 'Star Wars' },
			{ id: 'o2', title: 'Star Wars Saga' }
		];
		expect(
			encodeMentions('@Star Wars Saga and @Star Wars, not @Star Warsy or @Other', picked)
		).toBe('@[Star Wars Saga](output:o2) and @[Star Wars](output:o1), not @Star Warsy or @Other');
	});

	it('leaves a mention the user deleted', () => {
		expect(encodeMentions('just text', [{ id: 'o1', title: 'Space' }])).toBe('just text');
	});
});

describe('splitMentions', () => {
	it('splits text and mentions', () => {
		expect(splitMentions('Add to @[America First](output:o1) please')).toEqual([
			{ text: 'Add to ' },
			{ mention: { id: 'o1', title: 'America First' } },
			{ text: ' please' }
		]);
		expect(splitMentions('plain')).toEqual([{ text: 'plain' }]);
	});

	it('reads as plain text', () => {
		expect(plainMentions('@[A](output:o1) and @[B](output:o2)')).toBe('@A and @B');
	});
});
