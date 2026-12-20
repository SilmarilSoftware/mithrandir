import { describe, expect, it } from 'vitest';
import {
	greeting,
	jobLine,
	librariesLine,
	libraryJobs,
	nextSyncLine,
	proposalKind,
	readyForChat,
	serverGroups,
	serverLine,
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

describe('serverGroups', () => {
	const sync = job('plex.sync');
	const libs = [
		lib({ id: 'a', jobs: [sync] }),
		lib({ id: 'b', connectionId: 'c2', serverName: 'Cabin' }),
		lib({ id: 'c', title: 'Anime', jobs: [sync, job('index.library')] }),
		lib({ id: 'd', enabled: false })
	];

	it('groups the libraries that are on by server, with one sync per server', () => {
		const groups = serverGroups(libs);
		expect(groups.map((g) => [g.name, g.libraries.map((l) => l.id), g.sync?.id])).toEqual([
			['Basement', ['a', 'c'], 'j1'],
			['Cabin', ['b'], undefined]
		]);
	});

	it('leaves the server’s sync out of a library’s own jobs', () => {
		expect(libraryJobs(libs[2]).map((j) => j.type)).toEqual(['index.library']);
	});

	it('says when a server synced and syncs next', () => {
		const now = new Date('2026-11-26T18:02:00Z');
		const [group] = serverGroups([lib({ nextSyncAt: '2026-11-26T22:02:00Z' })]);
		expect(serverLine(group, now)).toBe('Synced 2 minutes ago · next sync in 4 hours');
		const [never] = serverGroups([lib({ syncedAt: null, syncedAutomatically: true })]);
		expect(serverLine(never, now)).toBe('Not synced yet');
	});

	it('counts what is organized, on how many servers, and what is not', () => {
		expect(librariesLine(libs)).toBe('3 libraries organized on 2 servers · 1 not organized yet');
		expect(librariesLine([lib()])).toBe('1 library organized');
		expect(librariesLine([lib({ enabled: false })])).toBe('1 not organized yet');
	});
});

describe('readyForChat', () => {
	it('counts the movies chat can search', () => {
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
		expect(jobLine(job('index.library'))).toBe('Getting movies ready for chat');
		expect(jobLine(job('index.library'), 'show')).toBe('Getting shows ready for chat');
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

	it('calls a TV library’s studios networks', () => {
		expect(proposalKind('collection', 'studio', 'show')).toBe('Collection · network');
		expect(proposalKind('collection', 'studio')).toBe('Collection · studio');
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
