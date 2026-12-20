import { describe, expect, it } from 'vitest';
import { contextRows, trimLine, trimNote, trimmed, type ChatContext } from './context';

const base: ChatContext = {
	percent: 36,
	model: 'Qwen3 8B',
	window: 16384,
	windowSet: true,
	instructions: 1000,
	words: 172,
	tools: 909,
	room: 4737,
	reserved: 10647,
	titles: 0,
	wordsOnly: 0,
	dropped: 0
};

describe('contextRows', () => {
	it('splits the room into what is used and what is free, then what is kept back', () => {
		const rows = contextRows(base);
		expect(rows.map((r) => [r.tone, r.tokens, r.share])).toEqual([
			['instructions', 1000, 17],
			['words', 172, 3],
			['tools', 909, 16],
			['free', 3656, 64],
			['reserved', 10647, undefined]
		]);
		expect(rows[2].detail).toBe('Details from its searches');
	});

	it('says how many searches were cut to titles, and never shows negative free room', () => {
		const rows = contextRows({ ...base, words: 900, tools: 4000, titles: 2 });
		expect(rows[2].detail).toBe('2 older searches cut to titles');
		expect(rows[3].tokens).toBe(0);
	});
});

describe('trimNote', () => {
	it('is empty until a turn gives up detail', () => {
		expect(trimmed(base)).toBe(0);
		expect(trimNote(base, 'movies')).toBe('');
	});

	it('names what a full chat gave up, in the library’s words', () => {
		expect(trimNote({ ...base, titles: 1 }, 'shows')).toBe(
			'This chat is full, so to make room 1 older search keeps only its titles. Mithrandir still knows which shows it showed you, but not their details.'
		);
		expect(trimNote({ ...base, titles: 2, wordsOnly: 1, dropped: 3 }, 'movies')).toBe(
			'This chat is full, so to make room 2 older searches keep only their titles, 1 older turn keeps only what was said and the 3 oldest turns are left out.'
		);
		expect(trimNote({ ...base, dropped: 1 }, 'movies')).toBe(
			'This chat is full, so to make room the oldest turn is left out.'
		);
	});
});

describe('trimLine', () => {
	it('speaks of titles while only searches were cut, and of the chat once more went', () => {
		expect(trimLine({ ...base, titles: 1 })).toBe(
			'Searches above now keep only their titles, to make room'
		);
		expect(trimLine({ ...base, titles: 1, wordsOnly: 1 })).toBe(
			'Mithrandir keeps less of the chat above, to make room'
		);
	});
});
