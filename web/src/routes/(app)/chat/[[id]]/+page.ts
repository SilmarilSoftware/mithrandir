import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

// /chat starts a new chat, in the library a ?library= link names or the
// composer's default; /chat/{id} opens one of the user's conversations. A
// ?prompt= link, such as a film page's, prefills the composer.
export const load: PageLoad = async ({ url, params }) => {
	const { data, error } = await api.GET('/api/v1/libraries');
	return {
		libraries: data?.libraries ?? [],
		conversationId: params.id ?? '',
		wanted: params.id ? '' : (url.searchParams.get('library') ?? ''),
		prompt: url.searchParams.get('prompt') ?? '',
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
