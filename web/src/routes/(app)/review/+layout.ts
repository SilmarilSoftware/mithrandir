import { api, problemDetail } from '#lib/api/client.ts';
import { libraryFilter } from '#lib/proposals/queue.svelte.ts';
import { states, tabOf, type ProposalState } from '#lib/proposals/states.ts';
import type { LayoutLoad } from './$types';

// Review shows every library's queue, narrowed to the one a ?library= link
// names. A ?state= link (from before the redesign) opens that state's tab.
export const load: LayoutLoad = async ({ url }) => {
	const { data, error } = await api.GET('/api/v1/libraries');
	const libraries = (data?.libraries ?? []).map(({ id, title, serverName }) => ({
		id,
		title,
		serverName
	}));
	const state = url.searchParams.get('state') as ProposalState | null;
	return {
		libraries,
		library: libraryFilter(libraries, url.searchParams.get('library')),
		tab: state && states.includes(state) ? tabOf(state) : undefined,
		failure: data ? '' : problemDetail(error, 'Could not list your libraries.')
	};
};
