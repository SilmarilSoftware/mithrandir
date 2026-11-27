import { api, problemDetail } from '$lib/api/client';
import type { PageLoad } from './$types';

export const load: PageLoad = async ({ params }) => {
	const { data, error } = await api.GET('/api/v1/outputs/{id}', {
		params: { path: { id: params.outputId } }
	});
	return {
		libraryId: params.id,
		output: data ?? null,
		failure: data ? '' : problemDetail(error, 'Could not load this collection or playlist.')
	};
};
