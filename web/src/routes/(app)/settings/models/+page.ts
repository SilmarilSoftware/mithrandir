import { api, problemDetail } from '$lib/api/client';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const [providers, roles, home] = await Promise.all([
		api.GET('/api/v1/admin/model-providers'),
		api.GET('/api/v1/admin/model-roles'),
		api.GET('/api/v1/home')
	]);
	return {
		providers: providers.data?.providers ?? [],
		roles: roles.data?.roles ?? [],
		// The search index's state is extra: without it the card says nothing is indexed.
		indexes: (home.data?.libraries ?? []).map((l) => l.index),
		failure:
			providers.data && roles.data
				? ''
				: problemDetail(providers.error ?? roles.error, 'Could not load model settings.')
	};
};
