import { redirect } from '@sveltejs/kit';
import { legacyPath } from '#lib/shell/routes.ts';
import type { PageLoad } from './$types';

// A route from before the Collections tab: send the bookmark to its new place.
export const load: PageLoad = ({ url }) => {
	redirect(308, legacyPath(url.pathname, url.search) ?? '/collections');
};
