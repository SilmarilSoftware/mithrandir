import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

// First-time setup reads the servers from plex.tv, the libraries, their
// status from the home summary and, for an admin, the model settings and the
// Plex webhook, and what the user made in Plex and could adopt. Only a
// servers failure is shown inside its step, with a retry, since plex.tv is
// the call most likely to fail; the optional adopt and webhook steps load
// theirs again themselves.
export const load: PageLoad = async ({ parent }) => {
	const { user } = await parent();
	const admin = user.role === 'admin';
	const [servers, libraries, home, adoptable, providers, roles, webhook] = await Promise.all([
		api.GET('/api/v1/servers'),
		api.GET('/api/v1/libraries'),
		api.GET('/api/v1/home'),
		api.GET('/api/v1/outputs/adoptable'),
		admin ? api.GET('/api/v1/admin/model-providers') : null,
		admin ? api.GET('/api/v1/admin/model-roles') : null,
		admin ? api.GET('/api/v1/admin/plex-webhook') : null
	]);
	const failed = [libraries, home, providers, roles].find((r) => r && !r.data);
	return {
		servers: servers.data?.servers ?? [],
		serverFailure: servers.data
			? ''
			: problemDetail(servers.error, 'Could not list your Plex servers.'),
		libraries: libraries.data?.libraries ?? [],
		syncs: libraries.data?.syncs ?? [],
		home: home.data?.libraries ?? [],
		models: admin
			? {
					providers: providers?.data?.providers ?? [],
					roles: roles?.data?.roles ?? [],
					fixed: providers?.data?.fixed ?? false
				}
			: null,
		webhook: webhook?.data ?? null,
		adoptable: adoptable.data ? (adoptable.data.adoptable ?? []) : null,
		failure: failed ? problemDetail(failed.error, 'Could not load your setup.') : ''
	};
};
