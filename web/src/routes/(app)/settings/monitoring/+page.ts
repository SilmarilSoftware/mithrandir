import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const { data, error } = await api.GET('/api/v1/admin/metrics-settings');
	return {
		/** The metrics settings, or null when they could not be loaded. */
		settings: data ?? null,
		failure: data ? '' : problemDetail(error, 'Could not load the monitoring settings.')
	};
};
