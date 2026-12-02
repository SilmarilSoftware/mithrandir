import { api, problemDetail } from '$lib/api/client';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const [{ data, error }, settings] = await Promise.all([
		api.GET('/api/v1/admin/libraries'),
		api.GET('/api/v1/admin/categorize-settings')
	]);
	return {
		libraries: data?.libraries ?? [],
		/** The categorize settings, or null when they could not be loaded. */
		categorize: settings.data ?? null,
		failure: data ? '' : problemDetail(error, 'Could not load your libraries.')
	};
};
