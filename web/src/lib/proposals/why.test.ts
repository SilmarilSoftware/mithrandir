import { describe, expect, it } from 'vitest';
import { whyLines, type ProposalWhy } from './why';

const why = (over: Partial<ProposalWhy> = {}): ProposalWhy => ({
	type: 'director',
	source: 'auto',
	explanation: '',
	itemCount: 3,
	inCollectionCount: 0,
	collections: [],
	...over
});

describe('whyLines', () => {
	it('says what an addition adds to', () => {
		expect(whyLines(why({ source: 'chat', itemCount: 2 }), 'Space')[0]).toBe(
			'Drafted in chat, to add 2 movies to Space.'
		);
		expect(whyLines(why({ source: 'agent', agent: 'Claude Code', itemCount: 2 }), 'Space')[0]).toBe(
			'Drafted by Claude Code, to add 2 movies to Space.'
		);
		expect(whyLines(why({ itemCount: 1 }), 'Space')[0]).toBe(
			'New in Plex, and it looks like it belongs in Space.'
		);
	});

	it('says where the proposal came from and that no movie is in a collection', () => {
		expect(whyLines(why())).toEqual([
			'Auto-categorize found 3 movies that belong together.',
			'None of them are in a Plex collection yet.'
		]);
		expect(whyLines(why({ source: 'chat', itemCount: 1 }))).toEqual([
			'Drafted in chat, with 1 movie.',
			'It is not in a Plex collection yet.'
		]);
	});

	it('names the agent that drafted it over MCP', () => {
		expect(whyLines(why({ source: 'agent', agent: 'Cursor' }))[0]).toBe(
			'Drafted by Cursor, with 3 movies.'
		);
		expect(whyLines(why({ source: 'agent' }))[0]).toBe('Drafted by an agent, with 3 movies.');
	});

	it('counts shows in a TV library', () => {
		expect(whyLines(why({ itemCount: 2 }), '', 'show')[0]).toBe(
			'Auto-categorize found 2 shows that belong together.'
		);
	});

	it('names up to three collections that already hold its movies, most first', () => {
		const collections = [
			{ title: 'Keaton', itemCount: 3 },
			{ title: 'Silents', itemCount: 2 },
			{ title: 'Comedy', itemCount: 1 },
			{ title: 'Favourites', itemCount: 1 }
		];
		expect(whyLines(why({ inCollectionCount: 3, collections }))[1]).toBe(
			'3 of them are already in a Plex collection: Keaton (3), Silents (2), Comedy (1) and 1 more.'
		);
		expect(
			whyLines(why({ inCollectionCount: 1, collections: [{ title: 'Keaton', itemCount: 1 }] }))[1]
		).toBe('1 of them is already in a Plex collection: Keaton (1).');
	});
});
