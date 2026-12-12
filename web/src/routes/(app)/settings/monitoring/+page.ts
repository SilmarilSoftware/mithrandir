import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const [settings, database] = await Promise.all([
		api.GET('/api/v1/admin/metrics-settings'),
		api.GET('/api/v1/admin/database')
	]);
	return {
		/** The metrics settings, or null when they could not be loaded. */
		settings: settings.data ?? null,
		failure: settings.data
			? ''
			: problemDetail(settings.error, 'Could not load the monitoring settings.'),
		/** The database's size and free space, or null when it could not be read. */
		database: database.data ?? null
	};
};
