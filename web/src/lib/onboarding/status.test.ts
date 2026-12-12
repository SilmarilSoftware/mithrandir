import { describe, expect, it } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import { needsSetup } from './status';

const admin = { id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' as const };
const member = { ...admin, role: 'member' as const };
const connection = { id: 'c1', machineIdentifier: 'pms-1', name: 'Basement' };
const roles = (model: string | null) => ({
	status: 200,
	body: {
		roles: ['chat', 'categorize', 'embed'].map((role) => ({
			role,
			providerId: model ? 'p1' : null,
			model
		}))
	}
});
const connections = (list: unknown[]) => ({ status: 200, body: { connections: list } });

describe('needsSetup', () => {
	it('sends anyone with no connected server to setup', async () => {
		stubApi({ 'GET /api/v1/connections': connections([]) });
		expect(await needsSetup(member)).toBe(true);
	});

	it('lets a member with a server through without asking about models', async () => {
		const seen = stubApi({ 'GET /api/v1/connections': connections([connection]) });
		expect(await needsSetup(member)).toBe(false);
		expect(seen.map((r) => new URL(r.url).pathname)).toEqual(['/api/v1/connections']);
	});

	it('sends an admin with a server but no models to setup', async () => {
		stubApi({
			'GET /api/v1/connections': connections([connection]),
			'GET /api/v1/admin/model-roles': roles(null)
		});
		expect(await needsSetup(admin)).toBe(true);
	});

	it('lets an admin with a server and models through', async () => {
		stubApi({
			'GET /api/v1/connections': connections([connection]),
			'GET /api/v1/admin/model-roles': roles('llama3')
		});
		expect(await needsSetup(admin)).toBe(false);
	});

	it('does not trap anyone on setup when the checks fail', async () => {
		stubApi({
			'GET /api/v1/connections': { status: 500, body: { detail: 'boom' } },
			'GET /api/v1/admin/model-roles': { status: 500, body: { detail: 'boom' } }
		});
		expect(await needsSetup(admin)).toBe(false);
	});
});
