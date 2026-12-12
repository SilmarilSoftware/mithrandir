import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async ({ parent }) => {
	const { user } = await parent();
	const [servers, webhook] = await Promise.all([
		api.GET('/api/v1/servers'),
		user.role === 'admin' ? api.GET('/api/v1/admin/plex-webhook') : null
	]);
	return {
		servers: servers.data?.servers ?? [],
		failure: servers.data ? '' : problemDetail(servers.error, 'Could not list your Plex servers.'),
		webhook: webhook?.data ?? null
	};
};
