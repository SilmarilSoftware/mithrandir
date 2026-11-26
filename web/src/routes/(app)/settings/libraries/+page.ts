import { api, problemDetail } from '$lib/api/client';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const { data, error } = await api.GET('/api/v1/admin/libraries');
	return {
		libraries: data?.libraries ?? [],
		failure: data ? '' : problemDetail(error, 'Could not load your libraries.')
	};
};
