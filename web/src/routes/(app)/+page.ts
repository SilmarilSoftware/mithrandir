import { redirect } from '@sveltejs/kit';
import { api, problemDetail } from '$lib/api/client';
import { needsSetup } from '$lib/onboarding/status';
import type { PageLoad } from './$types';

// Home is first-time setup until the user has a server (and, for an admin,
// a model for every job). After that it lists the user's libraries until the
// new Home page arrives.
export const load: PageLoad = async ({ parent }) => {
	const { user } = await parent();
	if (await needsSetup(user)) redirect(307, '/welcome');
	const { data, error } = await api.GET('/api/v1/libraries');
	return {
		libraries: data?.libraries ?? [],
		syncs: data?.syncs ?? [],
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
