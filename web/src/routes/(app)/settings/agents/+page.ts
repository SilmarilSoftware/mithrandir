import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const { data, error } = await api.GET('/api/v1/agent-tokens');
	return {
		/** The person's agent tokens, or null when they could not be loaded. */
		tokens: data ? (data.tokens ?? []) : null,
		failure: data ? '' : problemDetail(error, 'Could not load your agent tokens.')
	};
};
