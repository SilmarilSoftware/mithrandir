import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async ({ params }) => {
	const { data, error } = await api.GET('/api/v1/admin/chat-debug/snapshots/{id}', {
		params: { path: { id: params.id } }
	});
	return {
		snapshot: data,
		failure: data ? '' : problemDetail(error, 'Could not load this debug snapshot.')
	};
};
