import { describe, expect, it } from 'vitest';
import type { components } from '$lib/api/schema';
import { firstLookLines } from './firstlook';

type HomeLibrary = components['schemas']['HomeLibrary'];
type Job = components['schemas']['Job'];

const job = (type: string, status: Job['status'], done = 0, total = 0): Job => ({
	id: type,
	type,
	status,
	attempts: 1,
	progressDone: done,
	progressTotal: total,
	error: ''
});
const lib = (over: Partial<HomeLibrary> = {}): HomeLibrary => ({
	id: 'l1',
	connectionId: 'c1',
	serverName: 'Basement',
	title: 'Movies',
	mediaType: 'movie',
	enabled: true,
	itemCount: 21,
	syncedAt: null,
	syncState: 'never',
	index: { state: 'none', itemsEmbedded: 0, itemsTotal: 0 },
	jobs: [],
	stagedProposals: 0,
	...over
});
const words = (l: HomeLibrary, admin = true) =>
	firstLookLines(l, admin).map((x) => `${x.label}: ${x.text} (${x.state})`);

describe('firstLookLines', () => {
	it('waits for everything before the first sync', () => {
		expect(words(lib())).toEqual([
			'Sync: Not synced yet (waiting)',
			'Search index: Starts after the sync (waiting)',
			'Auto-categorize: Starts after the search index (waiting)'
		]);
	});

	it('follows the jobs that are queued or running', () => {
		const l = lib({
			jobs: [
				job('plex.sync', 'running', 5, 21),
				job('index.library', 'queued'),
				job('proposals.categorize', 'running')
			]
		});
		expect(words(l)).toEqual([
			'Sync: Reading movies: 5 of 21 (working)',
			'Search index: Waiting to start (working)',
			'Auto-categorize: Looking for groups… (working)'
		]);
	});

	it('says what each finished job left', () => {
		const l = lib({
			syncedAt: '2026-11-26T10:00:00Z',
			syncState: 'synced',
			index: { state: 'ready', itemsEmbedded: 21, itemsTotal: 21 },
			lastCategorize: { jobId: 'c1', status: 'succeeded', finishedAt: '2026-11-26T10:05:00Z' },
			stagedProposals: 2
		});
		expect(words(l)).toEqual([
			'Sync: 21 movies (done)',
			'Search index: 21 of 21 films ready for chat (done)',
			'Auto-categorize: 2 proposals waiting for review (done)'
		]);
	});

	it('shows failures, and gives a member no auto-categorize line', () => {
		const l = lib({
			syncedAt: '2026-11-26T10:00:00Z',
			index: { state: 'failed', itemsEmbedded: 3, itemsTotal: 21 },
			lastCategorize: { jobId: 'c1', status: 'failed', finishedAt: '2026-11-26T10:05:00Z' }
		});
		expect(words(l).slice(1)).toEqual([
			'Search index: Indexing stopped; it continues after the next sync (failed)',
			'Auto-categorize: The last run failed (failed)'
		]);
		expect(words(l, false)).toHaveLength(2);
	});
});
