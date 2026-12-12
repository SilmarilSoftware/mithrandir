import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const [{ data, error }, settings, sync] = await Promise.all([
		api.GET('/api/v1/admin/libraries'),
		api.GET('/api/v1/admin/categorize-settings'),
		api.GET('/api/v1/admin/sync-settings')
	]);
	return {
		libraries: data?.libraries ?? [],
		/** The categorize settings, or null when they could not be loaded. */
		categorize: settings.data ?? null,
		/** The sync schedule, or null when it could not be loaded. */
		sync: sync.data ?? null,
		failure: data ? '' : problemDetail(error, 'Could not load your libraries.')
	};
};
