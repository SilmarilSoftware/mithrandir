import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '$lib/testing/fetch';
import {
	nav,
	pickLibrary,
	refreshNav,
	selectLibrary,
	selectedLibrary,
	storedLibrary
} from './nav.svelte';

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
	nav.libraries = [];
	nav.libraryId = '';
	nav.staged = 0;
});
afterEach(() => vi.unstubAllGlobals());

describe('pickLibrary', () => {
	it('keeps the wanted library when it exists', () => {
		expect(pickLibrary([lib('l1'), lib('l2')], 'l2')).toBe('l2');
	});
	it('falls back to the first enabled library, then the first', () => {
		expect(pickLibrary([lib('l1', false), lib('l2')], 'gone')).toBe('l2');
		expect(pickLibrary([lib('l1', false)], '')).toBe('l1');
		expect(pickLibrary([], 'l1')).toBe('');
	});
});

describe('selectLibrary', () => {
	it('remembers the choice in this browser', () => {
		selectLibrary('l2');
		expect(nav.libraryId).toBe('l2');
		expect(storedLibrary()).toBe('l2');
	});
});

describe('refreshNav', () => {
	it('loads the enabled libraries, keeps the stored choice and counts staged proposals', async () => {
		localStorage.setItem('mithrandir.library', 'l2');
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
		expect(nav.libraries.map((l) => l.id)).toEqual(['l1', 'l2']);
		expect(nav.libraryId).toBe('l2');
		expect(selectedLibrary()?.title).toBe('Anime');
		expect(nav.staged).toBe(3);
		const query = new URL(seen[1].url).searchParams;
		expect(query.get('state')).toBe('staged');
	});

	it('selects the first library when the stored one is gone', async () => {
		localStorage.setItem('mithrandir.library', 'gone');
		stubApi({
			'GET /api/v1/libraries': { status: 200, body: { libraries: [lib('l1')], syncs: [] } },
			'GET /api/v1/libraries/l1/proposals': { status: 200, body: { proposals: [] } }
		});
		await refreshNav();
		expect(nav.libraryId).toBe('l1');
		expect(storedLibrary()).toBe('l1');
	});

	it('leaves the bar as it was when the libraries do not load', async () => {
		nav.staged = 4;
		stubApi({ 'GET /api/v1/libraries': { status: 500, body: { detail: 'down' } } });
		await refreshNav();
		expect(nav.staged).toBe(4);
	});
});
