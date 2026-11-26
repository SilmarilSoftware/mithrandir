import { redirect } from '@sveltejs/kit';
import { api, problemDetail } from '$lib/api/client';
import { needsSetup } from '$lib/onboarding/status';
import { libraryFor } from '$lib/shell/nav.svelte';
import type { PageLoad } from './$types';

// Home is first-time setup until the user has a server (and, for an admin,
// a model for every job). After that it is Home, about the selected library.
export const load: PageLoad = async ({ parent }) => {
	const { user } = await parent();
	if (await needsSetup(user)) redirect(307, '/welcome');
	const { data, error } = await api.GET('/api/v1/home');
	const libraries = data?.libraries ?? [];
	libraryFor(libraries, null);
	return {
		libraries,
		failure: data ? '' : problemDetail(error, 'Could not load Home.')
	};
};
