import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async ({ params }) => {
	const { data, error } = await api.GET('/api/v1/proposals/{id}', {
		params: { path: { id: params.id } }
	});
	return {
		proposal: data ?? null,
		failure: data ? '' : problemDetail(error, 'Could not load this proposal.')
	};
};
