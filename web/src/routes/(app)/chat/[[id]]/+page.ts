import { api, problemDetail } from '$lib/api/client';
import type { PageLoad } from './$types';

// /chat starts a new chat, in the library a ?library= link names or the
// composer's default; /chat/{id} opens one of the user's conversations.
export const load: PageLoad = async ({ url, params }) => {
	const { data, error } = await api.GET('/api/v1/libraries');
	return {
		libraries: data?.libraries ?? [],
		conversationId: params.id ?? '',
		wanted: params.id ? '' : (url.searchParams.get('library') ?? ''),
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
