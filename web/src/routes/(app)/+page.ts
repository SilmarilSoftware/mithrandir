import { redirect } from '@sveltejs/kit';
import { needsSetup } from '$lib/onboarding/status';
import type { PageLoad } from './$types';

// Home is first-time setup until the user has a server (and, for an admin,
// a model for every job); after that it is Libraries.
export const load: PageLoad = async ({ parent }) => {
	const { user } = await parent();
	redirect(307, (await needsSetup(user)) ? '/welcome' : '/libraries');
};
