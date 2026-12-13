/** What a library page shows: a title search and any combination of filters. */
export type BrowseQuery = {
	q: string;
	decade: number;
	genre: string;
	collection: '' | 'in' | 'none';
	offset: number;
};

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

/** Keep the shortcut to uncollected films visible. Each active chip
 * removes only its own filter, starting again on the first page. */
export function filterChips(base: string, query: BrowseQuery): Chip[] {
	const { collection, decade, genre } = query;
	const link = (pick: Partial<BrowseQuery>) => browseHref(base, { ...query, ...pick, offset: 0 });
	const chips = [
		{
			label: collection === 'in' ? 'In a collection' : 'Not in a collection',
			href: link({ collection: collection ? '' : 'none' }),
			current: Boolean(collection)
		}
	];
	if (decade) chips.push({ label: `${decade}s`, href: link({ decade: 0 }), current: true });
	if (genre) chips.push({ label: genre, href: link({ genre: '' }), current: true });
	return chips;
}
