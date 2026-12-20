import { describe, expect, it } from 'vitest';
import { liveSteps, parseInput, savedSteps, stepLine, turnLine, type Step } from './steps';
import { groupTurns } from './turns';

const step = (tool: string, input: Record<string, unknown>, over: Partial<Step> = {}): Step => ({
	tool,
	input,
	count: null,
	failed: false,
	done: true,
	...over
});
const msg = (id: string, role: 'user' | 'assistant' | 'tool', text = '', extra = {}) => ({
	id,
	role,
	text,
	toolCalls: null,
	toolResults: null,
	inputTokens: 0,
	outputTokens: 0,
	createdAt: '2026-11-26T07:00:00Z',
	...extra
});

describe('turnLine', () => {
	it('words the collection tools', () => {
		expect(stepLine(step('list_collections', {}), 'Movies')).toBe(
			'Looked at the collections in Movies'
		);
		expect(
			stepLine(step('draft_addition', { collection: 'Kung Fu' }, { count: 2 }), 'Movies')
		).toBe('Drafted movies to add to Kung Fu · 2 movies');
		const steps = [
			step('filter_library', { genre: 'Action' }, { count: 9 }),
			step('draft_addition', { collection: 'Kung Fu' }, { count: 2 })
		];
		expect(turnLine(steps, 'Movies')).toBe('Looked through Movies for action movies · 9 movies');
	});

	it('words a filter and the movies it found', () => {
		const steps = [
			step('filter_library', { genre: 'Comedy', yearTo: 1929 }, { count: 7 }),
			step('draft_proposal', { title: 'Silent Comedies' }, { count: 7 })
		];
		expect(turnLine(steps, 'Movies')).toBe(
			'Looked through Movies for comedy movies before 1930 · 7 movies'
		);
	});

	it.each([
		[{ director: 'Buster Keaton' }, 'Looked through Movies for movies by Buster Keaton'],
		[
			{ actor: 'Toshiro Mifune', yearFrom: 1950, yearTo: 1959 },
			'Looked through Movies for movies with Toshiro Mifune from 1950 to 1959'
		],
		[
			{ studio: 'Ghibli', yearFrom: 2000 },
			'Looked through Movies for movies from Ghibli from 2000 on'
		],
		[
			{ label: 'Halloween', year: 1978 },
			'Looked through Movies for movies labeled Halloween from 1978'
		],
		[{ genre: 'Western' }, 'Looked through Movies for western movies'],
		[{ maxMinutes: 90 }, 'Looked through Movies for movies of 90 minutes or less'],
		[{ minMinutes: 150 }, 'Looked through Movies for movies of 150 minutes or more'],
		[
			{ genre: 'Thriller', minMinutes: 80, maxMinutes: 100 },
			'Looked through Movies for thriller movies of 80 to 100 minutes'
		],
		[{}, 'Looked through Movies']
	])('words filter %j', (input, want) => {
		expect(turnLine([step('filter_library', input)], 'Movies')).toBe(want);
	});

	it('words each kind of call without tool names', () => {
		const lines = [
			step('search_library', { query: 'heists' }, { count: 1 }),
			step('similar_items', { item: 1 }, { count: 4 }),
			step('inspect_items', { items: [1, 2] }),
			step('suggest_candidates', { type: 'director' }),
			step('draft_proposal', { title: 'Heist Night' }, { count: 3 }),
			step('ask_user', { question: 'Which decade?' }),
			step('something_new', {})
		].map((s) => stepLine(s, 'Movies'));
		expect(lines).toEqual([
			'Searched Movies for “heists” · 1 movie',
			'Found movies in Movies like this one · 4 movies',
			'Checked the details of 2 movies',
			'Looked at director groups in Movies',
			'Drafted Heist Night · 3 movies',
			'Asked you a question',
			'Looked something up'
		]);
	});

	it('shows the running call while a turn works, and a call that failed', () => {
		const running = [
			step('filter_library', { genre: 'Horror' }, { count: 4 }),
			step('search_library', { query: 'slow burn' }, { done: false })
		];
		expect(turnLine(running, 'Movies')).toBe('Searching Movies for “slow burn”…');
		expect(turnLine([step('search_library', { query: 'x' }, { failed: true })], 'Movies')).toBe(
			'Searched Movies for “x” · didn’t work'
		);
	});

	it('speaks of a TV library’s shows', () => {
		const lines = [
			step('filter_library', { genre: 'Drama', studio: 'HBO' }, { count: 3 }),
			step('similar_items', { item: 1 }, { count: 1 }),
			step('inspect_items', {}),
			step('draft_addition', { collection: 'HBO' }, { count: 2 })
		].map((s) => stepLine(s, 'TV Shows', 'show'));
		expect(lines).toEqual([
			'Looked through TV Shows for drama shows from HBO · 3 shows',
			'Found shows in TV Shows like this one · 1 show',
			'Checked the details of some shows',
			'Drafted shows to add to HBO · 2 shows'
		]);
		expect(turnLine([step('search_library', { query: 'cops' }, { count: 2 })], 'TV', 'show')).toBe(
			'Searched TV for “cops” · 2 shows'
		);
	});

	it('uses the draft’s count when the main call found none', () => {
		const steps = [step('inspect_items', { items: [1] }), step('draft_proposal', {}, { count: 2 })];
		expect(turnLine(steps, 'Movies')).toBe('Checked the details of 1 movie · 2 movies');
		expect(turnLine([], 'Movies')).toBe('');
	});
});

describe('steps from the stream and from saved messages', () => {
	it('reads the stream’s short arguments and results', () => {
		expect(parseInput('genre: Comedy, yearTo: 1929')).toEqual({ genre: 'Comedy', yearTo: 1929 });
		const steps = liveSteps([
			{ tool: 'filter_library', input: 'genre: Comedy', summary: '20 of 31 items', done: true },
			{ tool: 'draft_proposal', input: 'title: Funny', summary: 'drafted 5 items', done: true },
			{ tool: 'search_library', input: 'query: cosy', summary: 'error: no index', done: true },
			{ tool: 'inspect_items', input: 'items: [1,2]', summary: '', done: false }
		]);
		expect(steps.map((s) => [s.count, s.failed, s.done])).toEqual([
			[31, false, true],
			[5, false, true],
			[null, true, true],
			[null, false, false]
		]);
		expect(steps[0].input).toEqual({ genre: 'Comedy' });
	});

	it('matches saved calls with their results and groups turns by user message', () => {
		const messages = [
			msg('m1', 'user', 'Find heists'),
			msg('m2', 'assistant', '', {
				toolCalls: [
					{ id: 't1', name: 'filter_library', input: { genre: 'Crime' } },
					{ id: 't2', name: 'search_library', input: { query: 'heist' } }
				]
			}),
			msg('m3', 'tool', '', {
				toolResults: [
					{ callId: 't1', name: 'filter_library', output: { total: 12, cards: '1 | A\n2 | B' } },
					{ callId: 't2', name: 'search_library', output: { cards: '1 | A\n\n2 | B\n' } }
				]
			}),
			msg('m4', 'assistant', 'Here are two.'),
			msg('m5', 'user', 'Thanks'),
			msg('m6', 'assistant', '', {
				toolCalls: [{ id: 't3', name: 'draft_proposal', input: '{"title":"Heists"}' }]
			}),
			msg('m7', 'tool', '', {
				toolResults: [
					{ callId: 't3', name: 'draft_proposal', output: '{"drafted":true,"items":2}' }
				]
			})
		];
		const turns = groupTurns(messages);
		expect(turns.map((t) => t.user?.id)).toEqual(['m1', 'm5']);
		expect(turns[0].steps.map((s) => s.count)).toEqual([12, 2]);
		expect(turns[0].replies.map((m) => m.text)).toEqual(['Here are two.']);
		expect(turns[0].messageIds).toEqual(['m1', 'm2', 'm3', 'm4']);
		expect(turns[1].steps).toEqual([step('draft_proposal', { title: 'Heists' }, { count: 2 })]);
		expect(
			savedSteps([
				msg('a', 'assistant', '', { toolCalls: [{ id: 'x', name: 'search_library', input: {} }] })
			])[0].count
		).toBeNull();
		expect(
			savedSteps([
				msg('a', 'assistant', '', { toolCalls: [{ id: 'x', name: 'search_library', input: {} }] }),
				msg('b', 'tool', '', {
					toolResults: [{ callId: 'x', name: 'search_library', output: { error: 'boom' } }]
				})
			])[0].failed
		).toBe(true);
	});

	it('keeps messages before the first user message in a turn of their own', () => {
		expect(groupTurns([msg('a', 'assistant', 'Hello')])).toEqual([
			{ user: null, steps: [], replies: [msg('a', 'assistant', 'Hello')], messageIds: ['a'] }
		]);
	});
});
