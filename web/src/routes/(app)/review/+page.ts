import { api, problemDetail } from '$lib/api/client';
import { libraryFor } from '$lib/shell/nav.svelte';
import { states, type ProposalState } from '$lib/proposals/states';
import type { PageLoad } from './$types';

// Review shows the selected library's queue, or the one a ?library= link names.
export const load: PageLoad = async ({ url }) => {
	const { data, error } = await api.GET('/api/v1/libraries');
	const state = url.searchParams.get('state') as ProposalState | null;
	return {
		libraryId: libraryFor(data?.libraries ?? [], url.searchParams.get('library')),
		state: state && states.includes(state) ? state : 'staged',
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
