import { api } from '$lib/api/client';
import type { components } from '$lib/api/schema';

type Library = components['schemas']['Library'];

// The top bar's state, shared by every page: the libraries the switcher
// offers, the selected one (remembered per browser), and how many proposals
// wait for review. The app layout refreshes it on every navigation.
export const nav = $state<{ libraries: Library[]; libraryId: string; staged: number }>({
	libraries: [],
	libraryId: '',
	staged: 0
});

const storageKey = 'mithrandir.library';

/** The library this browser picked last, or '' when none is stored. */
export function storedLibrary(): string {
	try {
		return localStorage.getItem(storageKey) ?? '';
	} catch {
		return '';
	}
}

/** Makes id the selected library and remembers it in this browser. */
export function selectLibrary(id: string): void {
	nav.libraryId = id;
	try {
		localStorage.setItem(storageKey, id);
	} catch {
		// Storage can be blocked; the choice then lasts until a reload.
	}
}

/**
 * The library to select: wanted when it is one of libraries, else the first
 * enabled one, else the first, else ''.
 */
export function pickLibrary<L extends { id: string; enabled: boolean }>(
	libraries: L[],
	wanted: string
): string {
	if (libraries.some((l) => l.id === wanted)) return wanted;
	return (libraries.find((l) => l.enabled) ?? libraries[0])?.id ?? '';
}

/**
 * The libraries the switcher offers: the ones Mithrandir organises, or all of
 * them when every one is off, so nothing disappears.
 */
export function switcherLibraries<L extends { enabled: boolean }>(all: L[]): L[] {
	const enabled = all.filter((l) => l.enabled);
	return enabled.length ? enabled : all;
}

/**
 * The library a page opens with: the one a ?library= link names, else this
 * browser's choice, else the first. It becomes the selection.
 */
export function libraryFor(all: Library[], wanted: string | null): string {
	const id = pickLibrary(switcherLibraries(all), wanted || nav.libraryId || storedLibrary());
	if (id) selectLibrary(id);
	return id;
}

/** The selected library, or undefined before the libraries load. */
export function selectedLibrary(): Library | undefined {
	return nav.libraries.find((l) => l.id === nav.libraryId);
}

/**
 * Reloads the switcher's libraries and the review count. Until the home
 * summary endpoint lands this counts staged proposals library by library.
 */
export async function refreshNav(): Promise<void> {
	const { data } = await api.GET('/api/v1/libraries');
	if (!data) return;
	const all = data.libraries ?? [];
	nav.libraries = switcherLibraries(all);
	const id = pickLibrary(nav.libraries, nav.libraryId || storedLibrary());
	if (id !== nav.libraryId) selectLibrary(id);
	const pages = await Promise.all(
		all.map((l) =>
			api.GET('/api/v1/libraries/{id}/proposals', {
				params: { path: { id: l.id }, query: { state: 'staged', limit: 200 } }
			})
		)
	);
	nav.staged = pages.reduce((n, p) => n + (p.data?.proposals?.length ?? 0), 0);
}
