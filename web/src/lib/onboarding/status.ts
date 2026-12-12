import { api } from '#lib/api/client.ts';
import type { SessionUser } from '#lib/session.svelte.ts';
import { modelsReady } from './steps';

// needsSetup reports whether the home page should send the user to the
// first-time setup page: they have no Plex server connected yet or, for an
// admin, no model for some role. It reads only the local database, never
// plex.tv. If the answer cannot be loaded, it says no, so a failing call
// never traps anyone on the setup page.
export async function needsSetup(user: SessionUser): Promise<boolean> {
	const [connections, roles] = await Promise.all([
		api.GET('/api/v1/connections'),
		user.role === 'admin' ? api.GET('/api/v1/admin/model-roles') : null
	]);
	if (connections.data && (connections.data.connections ?? []).length === 0) return true;
	return !!roles?.data && !modelsReady(roles.data.roles ?? []);
}
