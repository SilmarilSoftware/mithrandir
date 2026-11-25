import { api, problemDetail } from '$lib/api/client';
import type { PageLoad } from './$types';

// First-time setup reads the servers from plex.tv, the libraries and, for an
// admin, the model settings. Only a servers failure is shown inside its step,
// with a retry, since plex.tv is the call most likely to fail.
export const load: PageLoad = async ({ parent }) => {
	const { user } = await parent();
	const admin = user.role === 'admin';
	const [servers, libraries, providers, roles] = await Promise.all([
		api.GET('/api/v1/servers'),
		api.GET('/api/v1/libraries'),
		admin ? api.GET('/api/v1/admin/model-providers') : null,
		admin ? api.GET('/api/v1/admin/model-roles') : null
	]);
	const failed = [libraries, providers, roles].find((r) => r && !r.data);
	return {
		servers: servers.data?.servers ?? [],
		serverFailure: servers.data
			? ''
			: problemDetail(servers.error, 'Could not list your Plex servers.'),
		libraries: libraries.data?.libraries ?? [],
		syncs: libraries.data?.syncs ?? [],
		models: admin
			? { providers: providers?.data?.providers ?? [], roles: roles?.data?.roles ?? [] }
			: null,
		failure: failed ? problemDetail(failed.error, 'Could not load your setup.') : ''
	};
};
