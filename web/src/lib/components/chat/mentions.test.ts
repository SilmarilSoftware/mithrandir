import { describe, expect, it } from 'vitest';
import {
	encodeMentions,
	insertMention,
	matchMentions,
	mentionQuery,
	plainMentions,
	shiftMentions,
	splitMentions,
	unsendMentions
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
	it('writes each picked mention in place with its own ID, even when titles match', () => {
		const text = '@Westerns and @Westerns, not @Westernsy or @Other';
		const picked = [
			{ id: 'o2', title: 'Westerns', start: 14 },
			{ id: 'o1', title: 'Westerns', start: 0 },
			{ id: 'o3', title: 'Westerns', start: 29 }
		];
		expect(encodeMentions(text, picked)).toBe(
			'@[Westerns](output:o1) and @[Westerns](output:o2), not @Westernsy or @Other'
		);
	});

	it('leaves a mention the user edited or deleted', () => {
		expect(encodeMentions('just text', [{ id: 'o1', title: 'Space', start: 0 }])).toBe('just text');
		expect(encodeMentions('@Spice', [{ id: 'o1', title: 'Space', start: 0 }])).toBe('@Spice');
	});
});

describe('shiftMentions', () => {
	const m = (start: number) => ({ id: 'o1', title: 'Space', start });

	it('moves a mention after an edit and keeps one before it', () => {
		expect(shiftMentions('see @Space now', 'please see @Space now', [m(4)])).toEqual([m(11)]);
		expect(shiftMentions('@Space now', '@Space right now', [m(0)])).toEqual([m(0)]);
		expect(shiftMentions('@Space ', '@Space x', [m(0)])).toEqual([m(0)]);
	});

	it('drops a mention the edit touched', () => {
		expect(shiftMentions('@Space now', '@Spice now', [m(0)])).toEqual([]);
		expect(shiftMentions('a @Space', 'a ', [m(2)])).toEqual([]);
	});

	it('keeps two picks that share a title apart through edits', () => {
		const before = '@Space and @Space';
		const picked = [
			{ id: 'o1', title: 'Space', start: 0 },
			{ id: 'o2', title: 'Space', start: 11 }
		];
		const after = 'Is @Space and @Space';
		expect(encodeMentions(after, shiftMentions(before, after, picked))).toBe(
			'Is @[Space](output:o1) and @[Space](output:o2)'
		);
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

describe('unsendMentions', () => {
	it('puts a sent message back in the composer with its mentions picked', () => {
		const message = '@[Alien Anthology](output:o1) add the prequels';
		const { text, mentions } = unsendMentions(message);
		expect(text).toBe('@Alien Anthology add the prequels');
		expect(mentions).toEqual([{ id: 'o1', title: 'Alien Anthology', start: 0 }]);
		expect(encodeMentions(text, mentions)).toBe(message);
		expect(unsendMentions('plain')).toEqual({ text: 'plain', mentions: [] });
	});
});
