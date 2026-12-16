import { redirect } from '@sveltejs/kit';
import { isPublicDemo } from '#lib/api/client.ts';
import { safeReturnTo } from '#lib/signin.ts';
import type { PageLoad } from './$types';

// Nobody signs in to the public demo: the page they came from signs them in
// by itself.
export const load: PageLoad = async ({ url }) => {
	if (await isPublicDemo()) redirect(307, safeReturnTo(url.searchParams.get('returnTo')));
};
