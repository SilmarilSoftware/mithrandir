import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async ({ params }) => {
	const { data, error } = await api.GET('/api/v1/libraries/{id}/items/{itemId}', {
		params: { path: { id: params.id, itemId: params.itemId } }
	});
	return {
		libraryId: params.id,
		item: data,
		failure: data ? '' : problemDetail(error, 'Could not load this movie.')
	};
};
