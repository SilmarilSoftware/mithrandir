import { describe, expect, it } from 'vitest';
import { indexPhrase, type IndexStatus } from './status';

const status = (s: Partial<IndexStatus>): IndexStatus => ({
	state: 'none',
	itemsEmbedded: 0,
	itemsTotal: 0,
	...s
});
const job = (status: 'queued' | 'running', progressDone = 0, progressTotal = 0) => ({
	id: 'j1',
	type: 'index.library',
	status,
	attempts: 1,
	progressDone,
	progressTotal
});

describe('indexPhrase', () => {
	it.each([
		[
			status({ state: 'ready', itemsEmbedded: 21, itemsTotal: 21 }),
			'21 of 21 movies ready for chat'
		],
		[status({ state: 'building', job: job('queued') }), 'Indexing'],
		[status({ state: 'building', job: job('running', 3, 10) }), 'Indexing: 3 of 10 changed movies'],
		[
			status({ state: 'failed', error: 'boom' }),
			'Indexing stopped; it continues after the next sync'
		],
		[status({}), 'Not indexed yet'],
		[status({ unavailable: 'no model' }), 'No search index: no embedding model is picked']
	])('says %#', (s, want) => {
		expect(indexPhrase(s)).toBe(want);
	});

	it('speaks of a TV library’s shows', () => {
		expect(indexPhrase(status({ state: 'ready', itemsEmbedded: 9, itemsTotal: 9 }), 'show')).toBe(
			'9 of 9 shows ready for chat'
		);
		expect(indexPhrase(status({ state: 'building', job: job('running', 1, 2) }), 'show')).toBe(
			'Indexing: 1 of 2 changed shows'
		);
	});
});
