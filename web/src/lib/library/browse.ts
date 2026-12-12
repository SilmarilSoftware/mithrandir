import type { components } from '#lib/api/schema.js';

/** What a library page shows: a title search and at most one filter chip. */
export type BrowseQuery = {
	q: string;
	decade: number;
	genre: string;
	collection: '' | 'in' | 'none';
	offset: number;
};

export type LibraryFilters = components['schemas']['LibraryFilters'];

export type Chip = { label: string; href: string; current: boolean };

/** Reads a library page's query from its URL, dropping values the API refuses. */
export function parseBrowse(params: URLSearchParams): BrowseQuery {
	const decade = Number(params.get('decade')) || 0;
	const collection = params.get('collection');
	return {
		q: params.get('q') ?? '',
		decade: decade > 0 && decade % 10 === 0 ? decade : 0,
		genre: params.get('genre') ?? '',
		collection: collection === 'in' || collection === 'none' ? collection : '',
		offset: Math.max(0, Number(params.get('offset')) || 0)
	};
}

/** The link to a library page for a query, leaving out unset values. */
export function browseHref(base: string, query: Partial<BrowseQuery>): string {
	const params = new URLSearchParams();
	if (query.q) params.set('q', query.q);
	if (query.decade) params.set('decade', String(query.decade));
	if (query.genre) params.set('genre', query.genre);
	if (query.collection) params.set('collection', query.collection);
	if (query.offset) params.set('offset', String(query.offset));
	const search = params.toString();
	return search ? `${base}?${search}` : base;
}

/**
 * The filter chips for a library: All films, Collections, each decade and
 * genre the library has, and Not in a collection. Picking one keeps the
 * title search and starts again at the first page.
 */
export function filterChips(base: string, query: BrowseQuery, filters: LibraryFilters): Chip[] {
	const chip = (label: string, pick: Partial<BrowseQuery>): Chip => ({
		label,
		href: browseHref(base, { q: query.q, ...pick }),
		current:
			(pick.decade ?? 0) === query.decade &&
			(pick.genre ?? '') === query.genre &&
			(pick.collection ?? '') === query.collection
	});
	return [
		chip('All films', {}),
		chip('Collections', { collection: 'in' }),
		...(filters.decades ?? []).map((decade) => chip(`${decade}s`, { decade })),
		...(filters.genres ?? []).map((genre) => chip(genre, { genre })),
		chip('Not in a collection', { collection: 'none' })
	];
}
