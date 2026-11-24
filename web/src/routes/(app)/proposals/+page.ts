import { api, problemDetail } from '$lib/api/client';
import { states, type ProposalState } from '$lib/proposals/states';
import type { PageLoad } from './$types';

export const load: PageLoad = async ({ url }) => {
	const { data, error } = await api.GET('/api/v1/libraries');
	const libraries = data?.libraries ?? [];
	const wanted = url.searchParams.get('library');
	const state = url.searchParams.get('state') as ProposalState | null;
	return {
		libraries,
		libraryId: libraries.find((l) => l.id === wanted)?.id ?? libraries[0]?.id ?? '',
		state: state && states.includes(state) ? state : 'staged',
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
