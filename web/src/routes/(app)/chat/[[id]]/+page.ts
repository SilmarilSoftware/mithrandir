import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

// /chat starts a new chat, in the library a ?library= link names or the
// composer's default; /chat/{id} opens one of the user's conversations. A
// ?prompt= link, such as a film page's, prefills the composer. An admin who
// turned Debug on in Settings gets a Debug button on each turn. The chat
// models an admin offers fill the picker under the chat box; without them it hides.
export const load: PageLoad = async ({ url, params, parent }) => {
	const { user } = await parent();
	const [{ data, error }, debug, models, servers] = await Promise.all([
		api.GET('/api/v1/libraries'),
		user.role === 'admin' ? api.GET('/api/v1/admin/chat-debug') : null,
		api.GET('/api/v1/chat/models'),
		// A server owner can build a collection. A friend can build a playlist.
		params.id ? null : api.GET('/api/v1/connections')
	]);
	return {
		ownedConnections: (servers?.data?.connections ?? [])
			.filter((c) => c.role === 'owner')
			.map((c) => c.id),
		debug: debug?.data?.enabled ?? false,
		admin: user.role === 'admin',
		models: models.data?.models ?? [],
		libraries: data?.libraries ?? [],
		conversationId: params.id ?? '',
		wanted: params.id ? '' : (url.searchParams.get('library') ?? ''),
		prompt: url.searchParams.get('prompt') ?? '',
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
