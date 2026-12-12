import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async ({ params }) => {
	const { data, error } = await api.GET('/api/v1/admin/chat-turns/{id}/debug', {
		params: { path: { id: params.id } }
	});
	return {
		debug: data,
		failure: data ? '' : problemDetail(error, 'Could not load this chat turn.')
	};
};
