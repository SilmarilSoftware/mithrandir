// Where the app's places live, and where the routes from before the UI
// redesign and before the Collections tab send a bookmark now.
// Plain functions so the route files stay one line each.

import { resolve } from '$app/paths';

/**
 * The app's main places, in top bar order, with the review count on Review.
 * Collections stays current on a library's pages, which open from
 * Browse media.
 * Activity and Settings are tabs on desktop only: the phone tab bar keeps
 * four places and reaches them from the account menu.
 */
export function mainPlaces(staged: number) {
	return [
		{ href: resolve(''), label: 'Home' },
		{ href: resolve('chat'), label: 'Chat' },
		{ href: resolve('review'), label: 'Review', badge: staged },
		{ href: resolve('collections'), label: 'Collections', also: ['/libraries'] },
		{ href: resolve('activity'), label: 'Activity', desktopOnly: true },
		{ href: resolve('settings'), label: 'Settings', desktopOnly: true }
	];
}

/**
 * The settings pages, in menu order: the ones used most and that matter most
 * come first. `admin` pages are hidden from members.
 */
export const settingsPages = [
	{ path: '/settings/servers', label: 'Plex servers', admin: false },
	{ path: '/settings/libraries', label: 'Libraries', admin: true },
	{ path: '/settings/models', label: 'AI models', admin: true },
	{ path: '/settings/people', label: 'People', admin: true },
	{ path: '/settings/usage', label: 'Usage', admin: true },
	{ path: '/settings/monitoring', label: 'Monitoring', admin: true },
	{ path: '/settings/network', label: 'Network', admin: true },
	{ path: '/settings/debug', label: 'Debug', admin: true },
	{ path: '/settings/agents', label: 'Agents', admin: false },
	{ path: '/settings/about', label: 'About', admin: false }
] as const;

/** Whether a path is a settings page only admins may open. */
export function adminOnlySettings(pathname: string): boolean {
	return settingsPages.some(
		(p) => p.admin && (pathname === p.path || pathname.startsWith(p.path + '/'))
	);
}

/**
 * The path to route a URL by when its own cannot be decoded, for the
 * `reroute` hook: a malformed escape such as `/libraries/%E0/chat` makes the
 * router throw and leaves a blank page. Escaping every `%` lets it match a
 * route, whose page then sees the raw segment. Undefined for a path that
 * decodes, which routes as it is.
 */
export function routablePath(pathname: string): string | undefined {
	try {
		decodeURI(pathname);
		return undefined;
	} catch {
		return pathname.replaceAll('%', '%25');
	}
}

/**
 * The new place for a path from before the redesign, keeping its query, or
 * null when the path is not an old route.
 */
export function legacyPath(pathname: string, search = ''): string | null {
	const path = pathname.replace(/\/+$/, '') || '/';
	const query = new URLSearchParams(search);
	const withQuery = (to: string) => {
		const q = query.toString();
		return q ? `${to}?${q}` : to;
	};

	// A hand-typed or corrupted link can hold a malformed escape, which names
	// no library: the redirect then leaves the library out.
	const withLibrary = (segment: string, to: string) => {
		try {
			query.set('library', decodeURIComponent(segment));
		} catch {
			// URIError: keep the rest of the query.
		}
		return withQuery(to);
	};

	const chat = path.match(/^\/libraries\/([^/]+)\/chat$/);
	if (chat) return withLibrary(chat[1], '/chat');
	if (path === '/libraries') return withQuery('/collections');
	const outputs = path.match(/^\/libraries\/([^/]+)\/outputs$/);
	if (outputs) return withLibrary(outputs[1], '/collections');
	const output = path.match(/^\/libraries\/[^/]+\/outputs\/([^/]+)$/);
	if (output) return withQuery(`/collections/${output[1]}`);
	if (path === '/proposals') return withQuery('/review');
	const proposal = path.match(/^\/proposals\/([^/]+)$/);
	if (proposal) return withQuery(`/review/${proposal[1]}`);
	if (path === '/servers') return '/settings/servers';
	if (path === '/admin/users') return '/settings/people';
	if (path === '/admin/models') return '/settings/models';
	// The per-turn debug page became saved snapshots.
	if (path.startsWith('/admin/chat-turns/')) return '/settings/debug';
	if (path === '/admin' || path.startsWith('/admin/')) return '/settings';
	return null;
}
