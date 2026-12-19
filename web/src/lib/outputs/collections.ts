import type { components } from '#lib/api/schema.js';
import { countOf } from '#lib/library/nouns.ts';
import { kindLabel, type OutputKind } from './drift';

// The Collections tab's filters, as plain functions over the rows the page
// loads: which library, which kind, and a title search.

export type CollectionRow = components['schemas']['LibraryOutputSummary'];
export type AdoptableRow = components['schemas']['LibraryAdoptable'];

/** '' means every kind. */
export type KindFilter = '' | OutputKind;

export type CollectionFilter = {
	/** A library ID, or '' for every library. */
	library: string;
	kind: KindFilter;
	q: string;
};

const kindOptions: { value: KindFilter; label: string }[] = [
	{ value: '', label: 'All' },
	{ value: 'collection', label: 'Collections' },
	{ value: 'playlist', label: 'Playlists' }
];

/** Count both sources before applying the selected kind. */
export function countKinds(rows: { kind: OutputKind }[]) {
	const collections = rows.filter((r) => r.kind === 'collection').length;
	const counts = { '': rows.length, collection: collections, playlist: rows.length - collections };
	return kindOptions.map((o) => ({ ...o, count: counts[o.value] }));
}

export type CollectionSort = 'title' | 'title-desc' | 'most' | 'fewest';

export const sortOptions: { value: CollectionSort; label: string }[] = [
	{ value: 'title', label: 'Title A–Z' },
	{ value: 'title-desc', label: 'Title Z–A' },
	{ value: 'most', label: 'Most items' },
	{ value: 'fewest', label: 'Fewest items' }
];

// Keep leading articles out of the sort key, as Plex does.
const byTitle = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
const key = (title: string) => title.trim().replace(/^(the|an|a)\s+(?=\S)/i, '');

/** The same order in both views, without changing the loader's rows. */
export function sortCollections<R extends { title: string; itemCount: number }>(
	rows: R[],
	sort: CollectionSort
): R[] {
	return rows.toSorted((a, b) => {
		if (sort === 'most' && a.itemCount !== b.itemCount) return b.itemCount - a.itemCount;
		if (sort === 'fewest' && a.itemCount !== b.itemCount) return a.itemCount - b.itemCount;
		const title = byTitle.compare(key(a.title), key(b.title)) || byTitle.compare(a.title, b.title);
		return sort === 'title-desc' ? -title : title;
	});
}

const matches = (title: string, q: string) =>
	title.toLocaleLowerCase().includes(q.trim().toLocaleLowerCase());

/** The rows a filter keeps, in the order given. */
export function filterCollections<R extends { libraryId: string; kind: OutputKind; title: string }>(
	rows: R[],
	filter: CollectionFilter
): R[] {
	return rows.filter(
		(r) =>
			(!filter.library || r.libraryId === filter.library) &&
			(!filter.kind || r.kind === filter.kind) &&
			matches(r.title, filter.q)
	);
}

const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? '' : 's'}`;

/** "7 collections and 1 playlist", naming only the kinds a filter shows. */
export function countLine(rows: { kind: OutputKind }[], kind: KindFilter): string {
	const collections = plural(rows.filter((r) => r.kind === 'collection').length, 'collection');
	const playlists = plural(rows.filter((r) => r.kind === 'playlist').length, 'playlist');
	if (kind === 'collection') return collections;
	if (kind === 'playlist') return playlists;
	return `${collections} and ${playlists}`;
}

/** A card's line: "Collection · 13 films", plus the library when showing all. */
export function collectionMeta(
	row: { kind: OutputKind; itemCount: number; libraryTitle: string; mediaType: string },
	showLibrary: boolean
): string {
	return [
		kindLabel[row.kind],
		countOf(row.itemCount, row.mediaType),
		showLibrary ? row.libraryTitle : ''
	]
		.filter(Boolean)
		.join(' · ');
}

/** The library a ?library= link names, when it is one the page offers, else ''. */
export function pickedLibrary(libraries: { id: string }[], wanted: string | null): string {
	return libraries.some((l) => l.id === wanted) ? (wanted as string) : '';
}

/** The link to the Collections tab, on one library or on all of them. */
export function collectionsHref<T extends string>(base: T, library: string) {
	return library ? (`${base}?library=${encodeURIComponent(library)}` as const) : base;
}
