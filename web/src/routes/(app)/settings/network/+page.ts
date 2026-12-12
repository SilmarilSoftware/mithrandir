import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const [addresses, proxies] = await Promise.all([
		api.GET('/api/v1/admin/addresses'),
		api.GET('/api/v1/admin/trusted-proxies')
	]);
	return {
		/** The addresses, or null when they could not be loaded. */
		addresses: addresses.data ?? null,
		failure: addresses.data ? '' : problemDetail(addresses.error, 'Could not load the addresses.'),
		/** The trusted proxies, or null when they could not be loaded. */
		proxies: proxies.data ?? null,
		proxiesFailure: proxies.data
			? ''
			: problemDetail(proxies.error, 'Could not load the trusted proxies.')
	};
};
