import { api, problemDetail } from '$lib/api/client';
import { selectLibrary } from '$lib/shell/nav.svelte';
import type { PageLoad } from './$types';

// The collections and playlists Mithrandir manages in one library.
export const load: PageLoad = async ({ params }) => {
	selectLibrary(params.id);
	const [libraries, outputs] = await Promise.all([
		api.GET('/api/v1/libraries'),
		api.GET('/api/v1/libraries/{id}/outputs', { params: { path: { id: params.id } } })
	]);
	const library = libraries.data?.libraries?.find((l) => l.id === params.id);
	return {
		id: params.id,
		libraryTitle: library?.title ?? 'Library',
		outputs: outputs.data?.outputs ?? [],
		failure: outputs.data
			? ''
			: problemDetail(outputs.error, 'Could not load your collections and playlists.')
	};
};
