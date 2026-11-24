import { describe, expect, it } from 'vitest';
import { countByState, moves } from './states';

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
