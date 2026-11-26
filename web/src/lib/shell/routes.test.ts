import { describe, expect, it } from 'vitest';
import { adminOnlySettings, legacyPath } from './routes';

describe('legacyPath', () => {
	it.each([
		['/libraries', '', '/'],
		['/libraries/', '', '/'],
		['/libraries/l1/chat', '', '/chat?library=l1'],
		['/proposals', '', '/review'],
		['/proposals', '?library=l1&state=applied', '/review?library=l1&state=applied'],
		['/proposals/p9', '', '/review/p9'],
		['/servers', '', '/settings/servers'],
		['/admin', '', '/settings'],
		['/admin/users', '', '/settings/people'],
		['/admin/models', '', '/settings/models'],
		['/admin/chat-turns/m1', '', '/settings/debug/turns/m1'],
		['/admin/whatever', '', '/settings']
	])('sends %s%s to %s', (path, search, want) => {
		expect(legacyPath(path, search)).toBe(want);
	});

	it.each([
		'/',
		'/libraries/l1',
		'/libraries/l1/items/i1',
		'/chat',
		'/review',
		'/settings/servers'
	])('leaves the current route %s alone', (path) => {
		expect(legacyPath(path)).toBeNull();
	});
});

describe('adminOnlySettings', () => {
	it.each([
		['/settings/libraries', true],
		['/settings/models', true],
		['/settings/people', true],
		['/settings/debug', true],
		['/settings/debug/turns/m1', true],
		['/settings/servers', false],
		['/settings/about', false],
		['/settings/modelsx', false]
	])('%s is admin only: %s', (path, want) => {
		expect(adminOnlySettings(path)).toBe(want);
	});
});
