import { api, problemDetail } from '$lib/api/client';
import { selectLibrary } from '$lib/shell/nav.svelte';
import type { PageLoad } from './$types';

const pageSize = 50;

// Opening a library makes it the selected one, for the top bar and chat.
export const load: PageLoad = async ({ params, url }) => {
	selectLibrary(params.id);
	const q = url.searchParams.get('q') ?? '';
	const offset = Math.max(0, Number(url.searchParams.get('offset')) || 0);
	const [libraries, items] = await Promise.all([
		api.GET('/api/v1/libraries'),
		api.GET('/api/v1/libraries/{id}/items', {
			params: { path: { id: params.id }, query: { q, offset, limit: pageSize } }
		})
	]);
	return {
		id: params.id,
		title: libraries.data?.libraries?.find((l) => l.id === params.id)?.title ?? 'Library',
		q,
		page: items.data ?? { items: [], total: 0, offset, limit: pageSize },
		failure: items.data ? '' : problemDetail(items.error, 'Could not load this library.')
	};
};
