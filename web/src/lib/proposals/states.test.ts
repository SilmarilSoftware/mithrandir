import { describe, expect, it } from 'vitest';
import { countByState, kindLabel, moves, sourceText, tabOf } from './states';

describe('countByState', () => {
	it('counts every state, including empty ones', () => {
		const counts = countByState([{ state: 'staged' }, { state: 'staged' }, { state: 'applied' }]);
		expect(counts.staged).toBe(2);
		expect(counts.applied).toBe(1);
		expect(counts.rejected).toBe(0);
	});
});

describe('moves', () => {
	it.each([
		['staged', ['approved', 'rejected']],
		['approved', ['staged', 'rejected']],
		['rejected', ['approved', 'staged']],
		['applying', []],
		['applied', []],
		['apply_uncertain', []]
	] as const)('from %s allows %j', (from, want) => {
		expect(moves(from).map((m) => m.to)).toEqual(want);
	});
});

describe('tabOf', () => {
	it.each([
		['staged', 'waiting'],
		['approved', 'waiting'],
		['rejected', 'rejected'],
		['applying', 'in_plex'],
		['apply_pending', 'in_plex'],
		['applied', 'in_plex'],
		['apply_uncertain', 'in_plex']
	] as const)('lists %s under %s', (state, tab) => {
		expect(tabOf(state)).toBe(tab);
	});
});

describe('kindLabel', () => {
	it('reads known types and falls back to the type itself', () => {
		expect(kindLabel('director')).toBe('by director');
		expect(kindLabel('series')).toBe('series');
		expect(kindLabel('new_kind')).toBe('new kind');
	});

	it('calls a TV library’s studio groups networks', () => {
		expect(kindLabel('studio', 'show')).toBe('by network');
		expect(kindLabel('studio')).toBe('by studio');
	});
});

describe('sourceText', () => {
	it('names the agent that staged a proposal over MCP', () => {
		expect(sourceText({ source: 'agent', agent: 'Claude Code' })).toBe('Claude Code');
		expect(sourceText({ source: 'agent' })).toBe('Agent');
		expect(sourceText({ source: 'chat' })).toBe('Chat');
		expect(sourceText({ source: 'auto' })).toBe('Auto-categorize');
	});
});
