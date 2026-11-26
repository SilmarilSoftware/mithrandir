import { api, problemDetail } from '$lib/api/client';
import { libraryFor } from '$lib/shell/nav.svelte';
import type { PageLoad } from './$types';

// /chat starts a new chat in the selected library, or the one a ?library=
// link names; /chat/{id} opens one of the user's conversations.
export const load: PageLoad = async ({ url, params }) => {
	const { data, error } = await api.GET('/api/v1/libraries');
	const libraries = data?.libraries ?? [];
	if (!params.id) libraryFor(libraries, url.searchParams.get('library'));
	return {
		libraries,
		conversationId: params.id ?? '',
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
