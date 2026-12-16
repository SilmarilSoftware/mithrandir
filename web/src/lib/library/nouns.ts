// The words a library uses for what it holds: films in a movie library,
// shows in a TV library. Plex names a TV library's type "show". These match
// the server's kinds in internal/media; a new kind gets an entry in both.

export type Nouns = { one: string; many: string };

const words: Record<string, Nouns> = {
	movie: { one: 'film', many: 'films' },
	show: { one: 'show', many: 'shows' }
};

/**
 * A library's words for one of its items and for many: film and films, show
 * and shows. A type left out means a film, as every library was before TV.
 */
export function nouns(mediaType: string | undefined): Nouns {
	return words[mediaType ?? 'movie'] ?? { one: 'item', many: 'items' };
}

/** A count in a library's own words: "21 films", "1 show". */
export function countOf(n: number, mediaType: string | undefined): string {
	const w = nouns(mediaType);
	return counted(n, w.one, w.many);
}

/**
 * What some libraries hold together, each type in its own words, in the order
 * they come: "38 films and 12 shows".
 */
export function countsOf(libs: { mediaType: string; itemCount: number }[]): string {
	const held = new Map<string, number>();
	for (const l of libs) held.set(l.mediaType, (held.get(l.mediaType) ?? 0) + l.itemCount);
	return [...held].map(([type, n]) => countOf(n, type)).join(' and ');
}

/** A count with its word: "1 season", "4 seasons". */
export function counted(n: number, one: string, many = `${one}s`): string {
	return `${n} ${n === 1 ? one : many}`;
}

/** The word with a capital first letter, for a heading or a label: "Shows". */
export function capitalized(word: string): string {
	return word.charAt(0).toUpperCase() + word.slice(1);
}

/** Whether chat is offered in a library of this type. TV libraries get it later. */
export function chatsIn(mediaType: string | undefined): boolean {
	return (mediaType ?? 'movie') === 'movie';
}
