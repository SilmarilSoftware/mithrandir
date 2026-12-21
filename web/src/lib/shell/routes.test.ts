import { describe, expect, it } from 'vitest';
import { adminOnlySettings, legacyPath, mainPlaces, routablePath, settingsPages } from './routes';

describe('legacyPath', () => {
	it.each([
		['/libraries/l1/chat', '', '/chat?library=l1'],
		['/libraries', '', '/collections'],
		['/libraries/', '', '/collections'],
		['/libraries/l1/outputs', '', '/collections?library=l1'],
		['/libraries/l1/outputs/o7', '', '/collections/o7'],
		['/proposals', '', '/review'],
		['/proposals', '?library=l1&state=applied', '/review?library=l1&state=applied'],
		['/proposals/p9', '', '/review/p9'],
		['/servers', '', '/settings/servers'],
		['/admin', '', '/settings'],
		['/admin/users', '', '/settings/people'],
		['/admin/models', '', '/settings/models'],
		['/admin/chat-turns/m1', '', '/settings/debug'],
		['/admin/whatever', '', '/settings'],
		// A malformed escape names no library: go to the page without one.
		['/libraries/%E0/chat', '', '/chat'],
		['/libraries/%E0/chat', '?q=1', '/chat?q=1'],
		['/libraries/%E0/outputs', '', '/collections'],
		['/libraries/a%20b/chat', '', '/chat?library=a+b']
	])('sends %s%s to %s', (path, search, want) => {
		expect(legacyPath(path, search)).toBe(want);
	});

	it.each([
		'/',
		'/collections',
		'/collections/o7',
		'/libraries/l1',
		'/libraries/l1/items/i1',
		'/chat',
		'/review',
		'/settings/servers'
	])('leaves the current route %s alone', (path) => {
		expect(legacyPath(path)).toBeNull();
	});
});

describe('routablePath', () => {
	it('escapes every % of a path with a malformed escape', () => {
		expect(routablePath('/libraries/%E0/chat')).toBe('/libraries/%25E0/chat');
		expect(routablePath('/collections/%E0%20x')).toBe('/collections/%25E0%2520x');
	});

	it('leaves a path that decodes to route as it is', () => {
		expect(routablePath('/libraries/a%20b/chat')).toBeUndefined();
		expect(routablePath('/chat')).toBeUndefined();
	});
});

describe('mainPlaces', () => {
	it('puts Collections where Library was, current on library pages too', () => {
		const places = mainPlaces(0);
		expect(places.map((p) => p.label)).toEqual([
			'Home',
			'Chat',
			'Review',
			'Collections',
			'Activity',
			'Settings'
		]);
		expect(places[3]).toMatchObject({ href: '/collections', also: ['/libraries'] });
	});
});

describe('settingsPages', () => {
	// Most used and most important first; members see only their pages, in
	// the same order.
	it('lists the settings in menu order for admins and members', () => {
		expect(settingsPages.map((p) => p.label)).toEqual([
			'Plex servers',
			'Libraries',
			'AI models',
			'People',
			'Usage',
			'Monitoring',
			'Network',
			'Debug',
			'Agents',
			'About'
		]);
		expect(settingsPages.filter((p) => !p.admin).map((p) => p.label)).toEqual([
			'Plex servers',
			'Agents',
			'About'
		]);
	});
});

describe('adminOnlySettings', () => {
	it.each([
		['/settings/libraries', true],
		['/settings/network', true],
		['/settings/monitoring', true],
		['/settings/models', true],
		['/settings/people', true],
		['/settings/debug', true],
		['/settings/debug/snapshots/s1', true],
		['/settings/servers', false],
		['/settings/about', false],
		['/settings/agents', false],
		['/settings/modelsx', false]
	])('%s is admin only: %s', (path, want) => {
		expect(adminOnlySettings(path)).toBe(want);
	});
});
