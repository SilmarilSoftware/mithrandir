import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

const periods = [7, 30, 90, 365] as const;

export const load: PageLoad = async ({ url }) => {
	const days = periods.find((d) => String(d) === url.searchParams.get('days')) ?? 30;
	// Days start at the viewer's midnight.
	const utcOffset = -new Date().getTimezoneOffset();
	const [{ data, error }, settings] = await Promise.all([
		api.GET('/api/v1/admin/usage', { params: { query: { days, utcOffset } } }),
		api.GET('/api/v1/admin/usage-settings')
	]);
	return {
		days,
		/** The usage report, or null when it could not be loaded. */
		report: data ?? null,
		/** How long usage history is kept, or null when it could not be loaded. */
		settings: settings.data ?? null,
		failure: data ? '' : problemDetail(error, 'Could not load the usage report.')
	};
};
