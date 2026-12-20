import { describe, expect, it } from 'vitest';
import type { components } from '#lib/api/schema.js';
import { costText, lookFooter, lookGroups, lookRow } from './firstlook';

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
const words = (l: HomeLibrary, admin = true, owned = true) => {
	const r = lookRow(l, admin, owned);
	return `${r.text} (${r.state}, ${r.pick}${r.bar ? `, ${r.bar.done}/${r.bar.total}` : ''})`;
};
const synced = { syncedAt: '2026-11-26T10:00:00Z', syncState: 'synced' as const };
const indexed = {
	...synced,
	index: { state: 'ready' as const, itemsEmbedded: 21, itemsTotal: 21 }
};

describe('lookRow', () => {
	it('follows the sync, then the index, and can be ticked all along', () => {
		expect(words(lib())).toBe('Not synced yet (waiting, tick)');
		expect(words(lib({ jobs: [job('plex.sync', 'running', 5, 21)] }))).toBe(
			'Reading movies: 5 of 21 (working, tick, 5/21)'
		);
		expect(
			words(lib({ ...synced, itemCount: 1031, jobs: [job('index.library', 'running', 640, 1031)] }))
		).toBe('Indexing for chat: 640 of 1,031 (working, tick, 640/1031)');
		expect(words(lib({ ...synced, jobs: [job('index.library', 'queued')] }))).toBe(
			'Waiting to start (working, tick)'
		);
		expect(words(lib(indexed))).toBe('21 movies · ready for chat (done, tick)');
	});

	it('reads and counts a TV library in shows, and gets it ready for chat', () => {
		const tv = (over: Partial<HomeLibrary>) =>
			lib({ title: 'TV Shows', mediaType: 'show', ...over });
		expect(words(tv({ jobs: [job('plex.sync', 'running', 2, 9)] }))).toBe(
			'Reading shows: 2 of 9 (working, tick, 2/9)'
		);
		expect(words(tv({ ...synced, itemCount: 9 }))).toBe('9 shows (done, tick)');
		expect(words(tv({ ...synced, itemCount: 1 }))).toBe('1 show (done, tick)');
		expect(words(tv({ ...indexed, itemCount: 9 }))).toBe('9 shows · ready for chat (done, tick)');
	});

	it('says how a run goes and what it left, with no box', () => {
		expect(words(lib({ ...indexed, jobs: [job('proposals.categorize', 'running')] }))).toBe(
			'Looking for collections… (working, none)'
		);
		const ran = { jobId: 'c1', status: 'succeeded' as const, finishedAt: '2026-11-26T10:05:00Z' };
		expect(words(lib({ ...indexed, lastCategorize: ran, stagedProposals: 2 }))).toBe(
			'21 movies · 2 proposals waiting in Review (done, none)'
		);
		expect(words(lib({ ...indexed, lastCategorize: ran, stagedProposals: 1 }))).toBe(
			'21 movies · 1 proposal waiting in Review (done, none)'
		);
		expect(words(lib({ ...indexed, lastCategorize: { ...ran, status: 'failed' } }))).toBe(
			'21 movies · looking for collections failed; try again from Home (failed, none)'
		);
	});

	it('shows a stopped index, and gives a member and a shared server no box', () => {
		expect(
			words(lib({ ...synced, index: { state: 'failed', itemsEmbedded: 3, itemsTotal: 21 } }))
		).toBe('21 movies · indexing stopped; it continues after the next sync (failed, tick)');
		expect(words(lib(indexed), false)).toBe('21 movies · ready for chat (done, none)');
		expect(words(lib(indexed), true, false)).toBe('21 movies · ready for chat (done, owner)');
	});
});

describe('lookGroups', () => {
	const server = (name: string, connectionId: string, role: 'owner' | 'shared') => ({
		machineIdentifier: name,
		name,
		role,
		connectionId,
		listed: true
	});
	it('puts the servers the user owns first, then by name', () => {
		const libs = [
			lib({ id: 'a', connectionId: 'c3', serverName: 'JVision' }),
			lib({ id: 'b', connectionId: 'c2', serverName: 'lakehouse' }),
			lib({ id: 'c', connectionId: 'c1', serverName: 'choicetv', title: 'Anime Movies' }),
			lib({ id: 'd', connectionId: 'c1', serverName: 'choicetv' })
		];
		const servers = [
			server('JVision', 'c3', 'shared'),
			server('lakehouse', 'c2', 'owner'),
			server('choicetv', 'c1', 'owner')
		];
		const groups = lookGroups(libs, servers, true);
		expect(
			groups.map(
				(g) => `${g.server}: ${g.note}: ${g.rows.map((r) => `${r.lib.title} ${r.pick}`).join(', ')}`
			)
		).toEqual([
			'choicetv: Your server: Anime Movies tick, Movies tick',
			'lakehouse: Your server: Movies tick',
			'JVision: Shared with you: Movies owner'
		]);
	});
});

describe('costText', () => {
	const e = { groups: 25, tokensLow: 10000, tokensHigh: 20000 };
	it('prices a run on a priced cloud model and says nothing for a local one', () => {
		expect(costText({ ...e, costLow: 0.04, costHigh: 0.12 })).toBe('up to about $0.12');
		expect(costText({ ...e, costLow: 0.001, costHigh: 0.004 })).toBe('under $0.01');
		expect(costText(e)).toBe('');
		expect(costText(undefined)).toBe('');
	});
});

describe('lookFooter', () => {
	const e = { groups: 25, tokensLow: 10000, tokensHigh: 20000 };
	it('says where to ask later when nothing is ticked', () => {
		expect(lookFooter([])).toEqual({
			head: 'No suggestions for now.',
			note: 'You can ask for them any time from a library on Home.'
		});
	});
	it('adds up what the ticked libraries cost on a priced model', () => {
		expect(
			lookFooter([
				{ ...e, costLow: 0.05, costHigh: 0.14 },
				{ ...e, costLow: 0.05, costHigh: 0.18 }
			])
		).toEqual({
			head: 'Suggestions for 2 libraries will wait for you in Review.',
			note: 'Your categorize model is a paid cloud model: up to about $0.32 in all. Nothing changes in Plex until you approve.'
		});
		expect(lookFooter([e])).toEqual({
			head: 'Suggestions for 1 library will wait for you in Review.',
			note: 'Nothing changes in Plex until you approve.'
		});
	});
});
