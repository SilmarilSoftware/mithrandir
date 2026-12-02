// Where the app's places live, and where the routes from before the redesign
// (docs/specs/ui-redesign.md, Information architecture) and before the
// Collections tab send a bookmark now.
// Plain functions so the route files stay one line each.

import { resolve } from '$app/paths';

/**
 * The app's main places, in top bar order, with the review count on Review.
 * Collections stays current on a library's pages, which its Browse films
 * section opens.
 * Settings is a tab on desktop only: the phone tab bar keeps four places and
 * reaches Settings from the account menu.
 */
export function mainPlaces(staged: number) {
	return [
		{ href: resolve('/'), label: 'Home' },
		{ href: resolve('/chat'), label: 'Chat' },
		{ href: resolve('/review'), label: 'Review', badge: staged },
		{ href: resolve('/collections'), label: 'Collections', also: ['/libraries'] },
		{ href: resolve('/settings'), label: 'Settings', desktopOnly: true }
	];
}

/** The settings pages, in menu order. `admin` pages are hidden from members. */
export const settingsPages = [
	{ path: '/settings/servers', label: 'Plex servers', admin: false },
	{ path: '/settings/libraries', label: 'Libraries', admin: true },
	{ path: '/settings/network', label: 'Network', admin: true },
	{ path: '/settings/monitoring', label: 'Monitoring', admin: true },
	{ path: '/settings/models', label: 'AI models', admin: true },
	{ path: '/settings/people', label: 'People', admin: true },
	{ path: '/settings/debug', label: 'Debug', admin: true },
	{ path: '/settings/about', label: 'About', admin: false }
] as const;

/** Whether a path is a settings page only admins may open. */
export function adminOnlySettings(pathname: string): boolean {
	return settingsPages.some(
		(p) => p.admin && (pathname === p.path || pathname.startsWith(p.path + '/'))
	);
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

	const chat = path.match(/^\/libraries\/([^/]+)\/chat$/);
	if (chat) {
		query.set('library', decodeURIComponent(chat[1]));
		return withQuery('/chat');
	}
	if (path === '/libraries') return withQuery('/collections');
	const outputs = path.match(/^\/libraries\/([^/]+)\/outputs$/);
	if (outputs) {
		query.set('library', decodeURIComponent(outputs[1]));
		return withQuery('/collections');
	}
	const output = path.match(/^\/libraries\/[^/]+\/outputs\/([^/]+)$/);
	if (output) return withQuery(`/collections/${output[1]}`);
	if (path === '/proposals') return withQuery('/review');
	const proposal = path.match(/^\/proposals\/([^/]+)$/);
	if (proposal) return withQuery(`/review/${proposal[1]}`);
	if (path === '/servers') return '/settings/servers';
	if (path === '/admin/users') return '/settings/people';
	if (path === '/admin/models') return '/settings/models';
	const turn = path.match(/^\/admin\/chat-turns\/([^/]+)$/);
	if (turn) return `/settings/debug/turns/${turn[1]}`;
	if (path === '/admin' || path.startsWith('/admin/')) return '/settings';
	return null;
}
