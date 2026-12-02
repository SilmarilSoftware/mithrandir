import { api, problemDetail } from '$lib/api/client';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const { data, error } = await api.GET('/api/v1/admin/addresses');
	return {
		/** The addresses, or null when they could not be loaded. */
		addresses: data ?? null,
		failure: data ? '' : problemDetail(error, 'Could not load the addresses.')
	};
};
