import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const [providers, roles, chatModels, home] = await Promise.all([
		api.GET('/api/v1/admin/model-providers'),
		api.GET('/api/v1/admin/model-roles'),
		api.GET('/api/v1/admin/chat-models'),
		api.GET('/api/v1/home')
	]);
	const libraries = home.data?.libraries ?? [];
	return {
		providers: providers.data?.providers ?? [],
		roles: roles.data?.roles ?? [],
		chatModels: chatModels.data?.models ?? [],
		fixed: providers.data?.fixed ?? false,
		// The search index's state is extra: without it the card says nothing is indexed.
		indexes: libraries.map((l) => l.index),
		// For the cost of a cloud embedding model.
		films: libraries.filter((l) => l.enabled).reduce((n, l) => n + l.itemCount, 0),
		failure:
			providers.data && roles.data && chatModels.data
				? ''
				: problemDetail(
						providers.error ?? roles.error ?? chatModels.error,
						'Could not load model settings.'
					)
	};
};
