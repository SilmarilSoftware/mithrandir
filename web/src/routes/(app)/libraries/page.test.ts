import { isRedirect } from '@sveltejs/kit';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '$lib/testing/fetch';
import { load } from './+page';

const lib = (id: string, enabled = true) => ({
	id,
	connectionId: 'c1',
	serverName: 'Basement',
	title: id,
	mediaType: 'movie',
	enabled,
	itemCount: 1,
	syncedAt: null,
	syncState: 'synced' as const
});

const run = () => (load as (e: object) => Promise<unknown>)({});

afterEach(() => vi.unstubAllGlobals());

describe('the Library tab', () => {
	it('lists the libraries Mithrandir organises', async () => {
		stubApi({
			'GET /api/v1/libraries': {
				status: 200,
				body: { libraries: [lib('l1'), lib('l2'), lib('l3', false)], syncs: [] }
			}
		});
		const data = (await run()) as { libraries: { id: string }[] };
		expect(data.libraries.map((l) => l.id)).toEqual(['l1', 'l2']);
	});

	it('opens the only library straight away', async () => {
		stubApi({
			'GET /api/v1/libraries': {
				status: 200,
				body: { libraries: [lib('l1'), lib('l2', false)], syncs: [] }
			}
		});
		const thrown = await run().catch((e: unknown) => e);
		expect(isRedirect(thrown) && thrown.location).toBe('/libraries/l1');
	});
});
