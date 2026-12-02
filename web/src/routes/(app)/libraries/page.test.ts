import { isRedirect } from '@sveltejs/kit';
import { describe, expect, it } from 'vitest';
import { load as libraries } from './+page';
import { load as outputs } from './[id]/outputs/+page';
import { load as output } from './[id]/outputs/[outputId]/+page';

const run = (load: unknown, path: string) =>
	(async () =>
		(load as (e: object) => unknown)({ url: new URL(path, 'http://localhost') }))().catch(
		(e: unknown) => e
	);

describe('the routes the Collections tab replaced', () => {
	it.each([
		[libraries, '/libraries', '/collections'],
		[outputs, '/libraries/l1/outputs', '/collections?library=l1'],
		[output, '/libraries/l1/outputs/o7', '/collections/o7']
	])('send a bookmark to its new place (%#)', async (load, from, to) => {
		const thrown = await run(load, from);
		expect(isRedirect(thrown) && thrown.location).toBe(to);
	});
});
