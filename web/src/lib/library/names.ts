// How a library is named where two Plex servers can both have a "Movies".
// With one server a library is just its title. With libraries from two or
// more servers, a name on its own line says the server too ("Movies ·
// JVision"), and a list groups libraries under their server instead.

type Named = { id: string; title: string; serverName?: string };

/** Whether the libraries come from more than one server. */
export function manyServers(libraries: Named[]): boolean {
	return new Set(libraries.map((l) => l.serverName ?? '')).size > 1;
}

/**
 * Each library's name by id: its title, or "Movies · JVision" when the
 * libraries come from more than one server.
 */
export function libraryNames(libraries: Named[]): Map<string, string> {
	const many = manyServers(libraries);
	return new Map(
		libraries.map((l) => [l.id, many && l.serverName ? `${l.title} · ${l.serverName}` : l.title])
	);
}

/** The libraries grouped by server, servers in the order they first appear. */
export function byServer<L extends Named>(libraries: L[]): { server: string; libraries: L[] }[] {
	const groups: { server: string; libraries: L[] }[] = [];
	for (const l of libraries) {
		const server = l.serverName ?? '';
		const group = groups.find((g) => g.server === server);
		if (group) group.libraries.push(l);
		else groups.push({ server, libraries: [l] });
	}
	return groups;
}
