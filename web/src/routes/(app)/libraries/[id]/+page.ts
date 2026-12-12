import { api, problemDetail } from '#lib/api/client.ts';
import { parseBrowse } from '#lib/library/browse.ts';
import { rememberLibrary } from '#lib/shell/nav.svelte.ts';
import type { PageLoad } from './$types';

const pageSize = 60;

// Opening a library makes it the last one used, the default for asking and chat.
export const load: PageLoad = async ({ params, url }) => {
	rememberLibrary(params.id);
	const query = parseBrowse(url.searchParams);
	const [libraries, items] = await Promise.all([
		api.GET('/api/v1/libraries'),
		api.GET('/api/v1/libraries/{id}/items', {
			params: {
				path: { id: params.id },
				query: {
					q: query.q,
					decade: query.decade || undefined,
					genre: query.genre || undefined,
					collection: query.collection || undefined,
					offset: query.offset,
					limit: pageSize
				}
			}
		})
	]);
	const library = libraries.data?.libraries?.find((l) => l.id === params.id);
	return {
		id: params.id,
		library,
		title: library?.title ?? 'Library',
		query,
		page: items.data ?? {
			items: [],
			total: 0,
			offset: query.offset,
			limit: pageSize,
			filters: { decades: [], genres: [] }
		},
		failure: items.data ? '' : problemDetail(items.error, 'Could not load this library.')
	};
};
