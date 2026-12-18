import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import { load } from './+page';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

afterEach(() => vi.unstubAllGlobals());

type Loaded = { ownedConnections: string[]; libraries: { id: string }[] };
const run = load as unknown as (e: object) => Promise<Loaded>;

describe('the chat page', () => {
	it('offers TV libraries as well as film libraries', async () => {
		stubApi({
			'GET /api/v1/connections': {
				status: 200,
				body: {
					connections: [
						{ id: 'c1', role: 'owner' },
						{ id: 'c2', role: 'shared' }
					]
				}
			},
			'GET /api/v1/libraries': {
				status: 200,
				body: {
					libraries: [
						{ id: 'l1', title: 'Movies', mediaType: 'movie', enabled: true },
						{ id: 'l2', title: 'TV Shows', mediaType: 'show', enabled: true }
					],
					syncs: []
				}
			},
			'GET /api/v1/chat/models': { status: 200, body: { models: [] } }
		});
		const data = await run({
			url: new URL('/chat', 'http://localhost'),
			params: {},
			parent: async () => ({ user: { role: 'member' } })
		});
		expect(data.ownedConnections).toEqual(['c1']);
		expect(data.libraries.map((l) => l.id)).toEqual(['l1', 'l2']);
	});
});
