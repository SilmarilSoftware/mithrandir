import { api, problemDetail } from '$lib/api/client';
import { libraryFor } from '$lib/shell/nav.svelte';
import { states, tabOf, type ProposalState } from '$lib/proposals/states';
import type { LayoutLoad } from './$types';

// Review shows the selected library's queue, or the one a ?library= link
// names. A ?state= link (from before the redesign) opens that state's tab.
export const load: LayoutLoad = async ({ url }) => {
	const { data, error } = await api.GET('/api/v1/libraries');
	const state = url.searchParams.get('state') as ProposalState | null;
	return {
		libraryId: libraryFor(data?.libraries ?? [], url.searchParams.get('library')),
		tab: state && states.includes(state) ? tabOf(state) : undefined,
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
