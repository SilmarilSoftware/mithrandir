import { api, problemDetail } from '$lib/api/client';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const [providers, roles] = await Promise.all([
		api.GET('/api/v1/admin/model-providers'),
		api.GET('/api/v1/admin/model-roles')
	]);
	return {
		providers: providers.data?.providers ?? [],
		roles: roles.data?.roles ?? [],
		failure:
			providers.data && roles.data
				? ''
				: problemDetail(providers.error ?? roles.error, 'Could not load model settings.')
	};
};
