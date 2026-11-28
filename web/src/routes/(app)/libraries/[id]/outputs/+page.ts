import { api, problemDetail } from '$lib/api/client';
import { rememberLibrary } from '$lib/shell/nav.svelte';
import type { PageLoad } from './$types';

// The collections and playlists Mithrandir manages in one library, and
// those made in Plex that it could adopt.
export const load: PageLoad = async ({ params }) => {
	rememberLibrary(params.id);
	const path = { params: { path: { id: params.id } } };
	const [libraries, outputs, adoptable] = await Promise.all([
		api.GET('/api/v1/libraries'),
		api.GET('/api/v1/libraries/{id}/outputs', path),
		api.GET('/api/v1/libraries/{id}/outputs/adoptable', path)
	]);
	const library = libraries.data?.libraries?.find((l) => l.id === params.id);
	return {
		id: params.id,
		libraryTitle: library?.title ?? 'Library',
		outputs: outputs.data?.outputs ?? [],
		adoptable: adoptable.data?.adoptable ?? [],
		failure: outputs.data
			? ''
			: problemDetail(outputs.error, 'Could not load your collections and playlists.')
	};
};
