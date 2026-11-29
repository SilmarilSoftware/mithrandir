import { describe, expect, it } from 'vitest';
import {
	greeting,
	jobLine,
	libraryBadge,
	nextSyncLine,
	proposalKind,
	readyForChat,
	waitingLine,
	type HomeLibrary,
	type Job
} from './home';

const job = (type: string, status: Job['status'] = 'running', done = 0, total = 0): Job => ({
	id: 'j1',
	type,
	status,
	attempts: 1,
	progressDone: done,
	progressTotal: total
});

const lib = (over: Partial<HomeLibrary> = {}): HomeLibrary => ({
	id: 'l1',
	connectionId: 'c1',
	serverName: 'Basement',
	title: 'Movies',
	mediaType: 'movie',
	enabled: true,
	itemCount: 21,
	syncedAt: '2026-11-26T18:00:00Z',
	syncState: 'synced',
	index: { state: 'ready', itemsEmbedded: 21, itemsTotal: 21 },
	jobs: [],
	stagedProposals: 0,
	...over
});

describe('greeting', () => {
	it('follows the time of day', () => {
		expect(greeting(new Date(2026, 10, 26, 8), 'Mike')).toBe('Good morning, Mike.');
		expect(greeting(new Date(2026, 10, 26, 14), 'Mike')).toBe('Good afternoon, Mike.');
		expect(greeting(new Date(2026, 10, 26, 21), 'Mike')).toBe('Good evening, Mike.');
		expect(greeting(new Date(2026, 10, 26, 2), '')).toBe('Good evening.');
	});
});

describe('libraryBadge', () => {
	it.each([
		[lib(), 'All good'],
		[lib({ jobs: [job('plex.sync')] }), 'Working'],
		[lib({ index: { state: 'failed', itemsEmbedded: 0, itemsTotal: 21 } }), 'Problem'],
		[lib({ lastCategorize: { jobId: 'j', status: 'failed', finishedAt: '' } }), 'Problem'],
		[lib({ syncState: 'never', syncedAt: null }), 'Not synced yet']
	])('words a library card', (l, want) => {
		expect(libraryBadge(l).label).toBe(want);
	});
});

describe('readyForChat', () => {
	it('counts the films chat can search', () => {
		expect(readyForChat(lib())).toBe('21 of 21');
		expect(readyForChat(lib({ index: { state: 'none', itemsEmbedded: 0, itemsTotal: 0 } }))).toBe(
			'Not yet'
		);
	});
});

describe('jobLine', () => {
	it('names the job and its progress', () => {
		expect(jobLine(job('proposals.categorize', 'running', 3, 8))).toBe(
			'Auto-categorizing · 3 of 8'
		);
		expect(jobLine(job('plex.sync', 'queued'))).toBe('Syncing · waiting to start');
		expect(jobLine(job('index.library'))).toBe('Getting films ready for chat');
		expect(jobLine({ ...job('plex.sync', 'running', 3, 8), trigger: 'schedule' })).toBe(
			'Syncing automatically · 3 of 8'
		);
		expect(jobLine({ ...job('plex.sync'), trigger: 'manual' })).toBe('Syncing');
		expect(jobLine({ ...job('proposals.categorize', 'running', 3, 8), trigger: 'schedule' })).toBe(
			'Auto-categorizing after sync · 3 of 8'
		);
	});
});

describe('waitingLine', () => {
	it('says how many proposals wait and in which libraries', () => {
		const westerns = lib({ id: 'l2', title: 'Westerns' });
		expect(waitingLine([lib()])).toBe('Nothing waiting in Movies');
		expect(waitingLine([lib(), westerns])).toBe('Nothing waiting');
		expect(waitingLine([lib({ stagedProposals: 2 }), westerns])).toBe(
			'2 proposals waiting in Movies'
		);
		expect(waitingLine([lib({ stagedProposals: 1 }), { ...westerns, stagedProposals: 11 }])).toBe(
			'12 proposals waiting across 2 libraries'
		);
		expect(waitingLine([lib({ stagedProposals: 1, jobs: [job('proposals.categorize')] })])).toBe(
			'1 proposal waiting in Movies · auto-categorize is running'
		);
	});
});

describe('proposalKind', () => {
	it('puts the target before the kind of group', () => {
		expect(proposalKind('collection', 'director')).toBe('Collection · director');
		expect(proposalKind('playlist', '')).toBe('Playlist');
	});
});

describe('nextSyncLine', () => {
	const now = new Date('2026-11-29T12:00:00Z');
	it('says when the schedule syncs next', () => {
		expect(nextSyncLine(lib({ nextSyncAt: '2026-11-29T16:00:00Z' }), now)).toBe(
			'Next sync in 4 hours'
		);
		expect(nextSyncLine(lib({ nextSyncAt: '2026-11-29T12:20:00Z' }), now)).toBe(
			'Next sync in 20 minutes'
		);
	});
	it('says soon once the time has passed', () => {
		expect(nextSyncLine(lib({ nextSyncAt: '2026-11-29T11:00:00Z' }), now)).toBe('Next sync soon');
	});
	it('says nothing when the schedule is off', () => {
		expect(nextSyncLine(lib(), now)).toBe('');
	});
});
