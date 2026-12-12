import type { components } from '#lib/api/schema.js';

type Adoptable = components['schemas']['LibraryAdoptable'];
type Server = components['schemas']['Server'];
type Named = { id: string; title: string; connectionId: string; serverName?: string };

/** One library's drawer in setup's adopt step. */
export type AdoptLibrary = {
	id: string;
	/** The library's title, shown under its server's heading. */
	title: string;
	/** "Movies · JVision" with several servers, else the title: the list's name. */
	name: string;
	rows: Adoptable[];
};

/** A server's drawers; with one server there is one group and no heading. */
export type AdoptServer = {
	server: string;
	/** "Your server", or "Shared with you · only your own playlists". */
	note: string;
	owned: boolean;
	libraries: AdoptLibrary[];
};

/** A row's key: the same Plex rating key can be in two libraries. */
export const adoptKey = (a: Adoptable) => `${a.libraryId}:${a.kind}:${a.ratingKey}`;

// adoptGroups puts what can be adopted into one drawer per library, in the
// list's order, under the library's server: the servers the user owns first,
// then by name. Plex lets only a server's owner adopt its collections, so a
// shared server only ever offers the user's own playlists, and says so.
export function adoptGroups(
	rows: Adoptable[],
	libraries: Named[],
	servers: Server[]
): { many: boolean; servers: AdoptServer[] } {
	const groups = new Map<string, AdoptServer>();
	for (const a of rows) {
		const lib = libraries.find((l) => l.id === a.libraryId);
		const connection = lib?.connectionId ?? '';
		let g = groups.get(connection);
		if (!g) {
			const owned = servers.find((s) => s.connectionId === connection)?.role !== 'shared';
			g = {
				server: lib?.serverName ?? '',
				note: owned ? 'Your server' : 'Shared with you · only your own playlists',
				owned,
				libraries: []
			};
			groups.set(connection, g);
		}
		let drawer = g.libraries.find((d) => d.id === a.libraryId);
		if (!drawer) {
			const title = lib?.title ?? a.libraryTitle;
			drawer = { id: a.libraryId, title, name: title, rows: [] };
			g.libraries.push(drawer);
		}
		drawer.rows.push(a);
	}
	const out = [...groups.values()].sort(
		(a, b) => Number(b.owned) - Number(a.owned) || a.server.localeCompare(b.server)
	);
	const many = out.length > 1;
	if (many)
		for (const g of out)
			for (const d of g.libraries) if (g.server) d.name = `${d.title} · ${g.server}`;
	return { many, servers: out };
}

const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? '' : 's'}`;

function counts(list: Adoptable[]): string[] {
	const collections = list.filter((a) => a.kind === 'collection').length;
	const playlists = list.length - collections;
	return [
		collections ? plural(collections, 'collection') : '',
		playlists ? plural(playlists, 'playlist') : ''
	].filter(Boolean);
}

/** "2 collections and 1 playlist", naming only the kinds there are. */
export const things = (list: Adoptable[]) => counts(list).join(' and ');

/** "21 collections, 2 playlists": a drawer's header line. */
export const kinds = (list: Adoptable[]) => counts(list).join(', ');

/** How much of a drawer is selected: "All selected", "None selected" or "20 of 23". */
export function pickedText(picked: number, total: number): string {
	if (picked === total) return 'All selected';
	if (picked === 0) return 'None selected';
	return `${picked} of ${total}`;
}
