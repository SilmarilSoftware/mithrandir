import { api, problemDetail } from '#lib/api/client.ts';
import { libraryNames, manyServers } from '#lib/library/names.ts';
import type { PageLoad } from './$types';

// The Activity page: every change Mithrandir made to the person's
// collections and playlists, newest first. Entries name their library only
// when there is more than one.
export const load: PageLoad = async () => {
	const [activity, libraries] = await Promise.all([
		api.GET('/api/v1/activity'),
		api.GET('/api/v1/libraries')
	]);
	const libs = libraries.data?.libraries ?? [];
	const named =
		libs.length > 1 || manyServers(libs) ? libraryNames(libs) : new Map<string, string>();
	return {
		entries: activity.data?.entries ?? [],
		next: activity.data?.next,
		libraries: named,
		mediaTypes: new Map(libs.map((l) => [l.id, l.mediaType])),
		failure: activity.data ? '' : problemDetail(activity.error, 'Could not load your activity.')
	};
};
