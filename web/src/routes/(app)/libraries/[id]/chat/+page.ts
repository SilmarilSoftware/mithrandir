import { api } from '$lib/api/client';
import type { PageLoad } from './$types';

export const load: PageLoad = async ({ params }) => {
	const { data } = await api.GET('/api/v1/libraries');
	return {
		id: params.id,
		title: data?.libraries?.find((l) => l.id === params.id)?.title ?? 'Library'
	};
};
