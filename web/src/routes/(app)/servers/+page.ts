import { api, problemDetail } from '$lib/api/client';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const { data, error } = await api.GET('/api/v1/servers');
	return {
		servers: data?.servers ?? [],
		failure: data ? '' : problemDetail(error, 'Could not list your Plex servers.')
	};
};
