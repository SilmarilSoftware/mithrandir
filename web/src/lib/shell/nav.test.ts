import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import * as navModule from './nav.svelte';

const { defaultLibrary, nav, offeredLibraries, refreshNav, rememberLibrary, storedLibrary } =
	navModule;

const lib = (id: string, enabled = true) => ({
	id,
	connectionId: 'c1',
	serverName: 'Basement',
	title: id === 'l1' ? 'Movies' : 'Anime',
	mediaType: 'movie',
	enabled,
	itemCount: 20,
	syncedAt: null,
	syncState: 'synced' as const
});

beforeEach(() => {
	localStorage.clear();
	nav.staged = 0;
});
afterEach(() => vi.unstubAllGlobals());

describe('the top bar state', () => {
	it('holds no library selection, only the review count', () => {
		expect(Object.keys(nav)).toEqual(['staged']);
		for (const gone of ['selectLibrary', 'pickLibrary', 'libraryFor', 'selectedLibrary'])
			expect(navModule).not.toHaveProperty(gone);
	});
});

describe('defaultLibrary', () => {
	it('keeps the wanted library when it exists', () => {
		expect(defaultLibrary([lib('l1'), lib('l2')], 'l2')).toBe('l2');
	});
	it('falls back to the first enabled library, then the first', () => {
		expect(defaultLibrary([lib('l1', false), lib('l2')], 'gone')).toBe('l2');
		expect(defaultLibrary([lib('l1', false)], '')).toBe('l1');
		expect(defaultLibrary([], 'l1')).toBe('');
	});
});

describe('offeredLibraries', () => {
	it('offers the enabled libraries, or all of them when none is', () => {
		expect(offeredLibraries([lib('l1'), lib('l2', false)]).map((l) => l.id)).toEqual(['l1']);
		expect(offeredLibraries([lib('l1', false), lib('l2', false)]).map((l) => l.id)).toEqual([
			'l1',
			'l2'
		]);
	});
});

describe('rememberLibrary', () => {
	it('remembers the last library used in this browser', () => {
		expect(storedLibrary()).toBe('');
		rememberLibrary('l2');
		expect(storedLibrary()).toBe('l2');
	});
});

describe('refreshNav', () => {
	it('counts staged proposals in every library', async () => {
		const seen = stubApi({
			'GET /api/v1/libraries': {
				status: 200,
				body: { libraries: [lib('l1'), lib('l2'), lib('l3', false)], syncs: [] }
			},
			'GET /api/v1/libraries/l1/proposals': { status: 200, body: { proposals: [{}, {}] } },
			'GET /api/v1/libraries/l2/proposals': { status: 200, body: { proposals: [{}] } },
			'GET /api/v1/libraries/l3/proposals': { status: 200, body: { proposals: [] } }
		});
		await refreshNav();
		expect(nav.staged).toBe(3);
		const query = new URL(seen[1].url).searchParams;
		expect(query.get('state')).toBe('staged');
		expect(storedLibrary()).toBe('');
	});

	it('leaves the bar as it was when the libraries do not load', async () => {
		nav.staged = 4;
		stubApi({ 'GET /api/v1/libraries': { status: 500, body: { detail: 'down' } } });
		await refreshNav();
		expect(nav.staged).toBe(4);
	});
});
