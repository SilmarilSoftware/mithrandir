import { redirect } from '@sveltejs/kit';
import { api, problemDetail } from '$lib/api/client';
import { offeredLibraries } from '$lib/shell/nav.svelte';
import type { PageLoad } from './$types';

// The Library tab: the user's libraries, or straight to the only one.
export const load: PageLoad = async () => {
	const { data, error } = await api.GET('/api/v1/libraries');
	const libraries = offeredLibraries(data?.libraries ?? []);
	if (libraries.length === 1) redirect(307, `/libraries/${libraries[0].id}`);
	return {
		libraries,
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
