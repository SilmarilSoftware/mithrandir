import { api, problemDetail } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async () => {
	const [settings, list] = await Promise.all([
		api.GET('/api/v1/admin/chat-debug'),
		api.GET('/api/v1/admin/chat-debug/snapshots')
	]);
	const failed = settings.error ?? list.error;
	return {
		enabled: settings.data?.enabled ?? false,
		snapshots: list.data?.snapshots ?? [],
		failure: failed ? problemDetail(failed, 'Could not load your debug settings.') : ''
	};
};
