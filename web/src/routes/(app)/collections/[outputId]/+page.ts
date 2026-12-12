import { api, problemDetail } from '#lib/api/client.ts';
import { libraryNames } from '#lib/library/names.ts';
import type { PageLoad } from './$types';

export const load: PageLoad = async ({ params }) => {
	const [{ data, error }, libraries] = await Promise.all([
		api.GET('/api/v1/outputs/{id}', { params: { path: { id: params.outputId } } }),
		api.GET('/api/v1/libraries')
	]);
	// With libraries on two or more servers the library's name says which.
	const name = data && libraryNames(libraries.data?.libraries ?? []).get(data.libraryId);
	return {
		output: data ? { ...data, libraryTitle: name || data.libraryTitle } : null,
		failure: data ? '' : problemDetail(error, 'Could not load this collection or playlist.')
	};
};
