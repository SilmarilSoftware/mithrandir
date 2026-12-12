import { api } from '#lib/api/client.ts';

// The top bar's state, shared by every page: how many proposals wait for
// review. The app layout refreshes it on every navigation.
export const nav = $state<{ staged: number }>({ staged: 0 });

const storageKey = 'mithrandir.library';

/** The library this browser used last, or '' when none is stored. */
export function storedLibrary(): string {
	try {
		return localStorage.getItem(storageKey) ?? '';
	} catch {
		return '';
	}
}

/**
 * Remembers id as the library this browser used last: the default for the
 * ask box and the chat composer.
 */
export function rememberLibrary(id: string): void {
	try {
		localStorage.setItem(storageKey, id);
	} catch {
		// Storage can be blocked; the pickers then fall back to the first library.
	}
}

/**
 * The library a picker opens on: wanted when it is one of libraries, else
 * the first enabled one, else the first, else ''.
 */
export function defaultLibrary<L extends { id: string; enabled: boolean }>(
	libraries: L[],
	wanted: string
): string {
	if (libraries.some((l) => l.id === wanted)) return wanted;
	return (libraries.find((l) => l.enabled) ?? libraries[0])?.id ?? '';
}

/**
 * The libraries a picker or list offers: the ones Mithrandir organises, or
 * all of them when every one is off, so nothing disappears.
 */
export function offeredLibraries<L extends { enabled: boolean }>(all: L[]): L[] {
	const enabled = all.filter((l) => l.enabled);
	return enabled.length ? enabled : all;
}

/**
 * Reloads the review count. Until the home summary endpoint lands this
 * counts staged proposals library by library.
 */
export async function refreshNav(): Promise<void> {
	const { data } = await api.GET('/api/v1/libraries');
	if (!data) return;
	const pages = await Promise.all(
		(data.libraries ?? []).map((l) =>
			api.GET('/api/v1/libraries/{id}/proposals', {
				params: { path: { id: l.id }, query: { state: 'staged', limit: 200 } }
			})
		)
	);
	nav.staged = pages.reduce((n, p) => n + (p.data?.proposals?.length ?? 0), 0);
}
