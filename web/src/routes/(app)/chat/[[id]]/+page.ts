import { api, problemDetail } from '#lib/api/client.ts';
import { chatsIn } from '#lib/library/nouns.ts';
import type { PageLoad } from './$types';

// /chat starts a new chat, in the library a ?library= link names or the
// composer's default; /chat/{id} opens one of the user's conversations. A
// ?prompt= link, such as a film page's, prefills the composer. An admin who
// turned Debug on in Settings gets a Debug button on each turn. The chat
// models an admin offers fill the picker beside Send; without them it hides.
// TV libraries have no chat yet, so the picker leaves them out.
export const load: PageLoad = async ({ url, params, parent }) => {
	const { user } = await parent();
	const [{ data, error }, debug, models] = await Promise.all([
		api.GET('/api/v1/libraries'),
		user.role === 'admin' ? api.GET('/api/v1/admin/chat-debug') : null,
		api.GET('/api/v1/chat/models')
	]);
	return {
		debug: debug?.data?.enabled ?? false,
		admin: user.role === 'admin',
		models: models.data?.models ?? [],
		libraries: (data?.libraries ?? []).filter((l) => chatsIn(l.mediaType)),
		conversationId: params.id ?? '',
		wanted: params.id ? '' : (url.searchParams.get('library') ?? ''),
		prompt: url.searchParams.get('prompt') ?? '',
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
