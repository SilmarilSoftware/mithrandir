import { api, problemDetail } from '$lib/api/client';
import { libraryFor } from '$lib/shell/nav.svelte';
import type { PageLoad } from './$types';

// Chat talks to the selected library, or the one a ?library= link names.
export const load: PageLoad = async ({ url }) => {
	const { data, error } = await api.GET('/api/v1/libraries');
	const libraries = data?.libraries ?? [];
	return {
		libraries,
		id: libraryFor(libraries, url.searchParams.get('library')),
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
