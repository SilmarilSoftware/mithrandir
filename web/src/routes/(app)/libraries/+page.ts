import { api, problemDetail } from '$lib/api/client';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const { data, error } = await api.GET('/api/v1/libraries');
	return {
		libraries: data?.libraries ?? [],
		syncs: data?.syncs ?? [],
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
