import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const [users, invitations] = await Promise.all([
		api.GET('/api/v1/admin/users'),
		api.GET('/api/v1/admin/invitations')
	]);
	return {
		users: users.data?.users ?? [],
		invitations: invitations.data?.invitations ?? [],
		failure:
			users.data && invitations.data
				? ''
				: problemDetail(users.error ?? invitations.error, 'Could not load users and invitations.')
	};
};
