import { api, problemDetail } from '#lib/api/client.ts';
import { filterCollections, pickedLibrary } from '#lib/outputs/collections.ts';
import { offeredLibraries } from '#lib/shell/nav.svelte.ts';
import type { PageLoad } from './$types';

// The Collections tab: every collection and playlist Mithrandir manages for
// the user, across libraries, then what was made in Plex and the libraries
// to browse. A ?library= link opens it on one library.
export const load: PageLoad = async ({ url }) => {
	const [libraries, outputs, adoptable] = await Promise.all([
		api.GET('/api/v1/libraries'),
		api.GET('/api/v1/outputs'),
		api.GET('/api/v1/outputs/adoptable')
	]);
	const offered = offeredLibraries(libraries.data?.libraries ?? []);
	const library = pickedLibrary(offered, url.searchParams.get('library'));
	return {
		libraries: offered,
		library,
		outputs: outputs.data?.outputs ?? [],
		adoptable: filterCollections(adoptable.data?.adoptable ?? [], { library, kind: '', q: '' }),
		failure: outputs.data
			? ''
			: problemDetail(outputs.error, 'Could not load your collections and playlists.')
	};
};
