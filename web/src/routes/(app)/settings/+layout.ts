import { redirect } from '@sveltejs/kit';
import { adminOnlySettings } from '#lib/shell/routes.ts';
import type { LayoutLoad } from './$types';

// Members see the settings they can use; an admin page sends them to the first.
export const load: LayoutLoad = async ({ parent, url }) => {
	const { user } = await parent();
	if (user.role !== 'admin' && adminOnlySettings(url.pathname)) redirect(307, '/settings/servers');
};
