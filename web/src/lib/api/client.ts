import createClient from 'openapi-fetch';
import { goto } from '$app/navigation';
import { csrfToken, session, setSession } from '#lib/session.svelte.ts';
import { signInPath } from '#lib/signin.ts';
import type { paths } from './schema';

const unsafe = new Set(['POST', 'PUT', 'PATCH', 'DELETE']);

// The typed client for the Go API. Types come from api/openapi.json through
// openapi-typescript (`make gen`); never edit schema.d.ts by hand. The base
// URL is this page's origin, and `fetch` is looked up on each call so unit
// tests (where Request needs an absolute URL) can stub it.
export const api = createClient<paths>({
	baseUrl: globalThis.location?.origin ?? '',
	fetch: (request) => globalThis.fetch(request)
});

// Every unsafe request carries the session's CSRF token once there is one.
api.use({
	onRequest({ request }) {
		const token = csrfToken();
		if (token && unsafe.has(request.method)) request.headers.set('X-CSRF-Token', token);
		return request;
	}
});

// A 401 on any call but sign-in itself means the session ended under the
// page, for example because plex.tv refused the account token and the server
// signed the person out everywhere. Forget the session and send them to sign
// in, coming back to this page. The caller still gets its 401.
api.use({
	onResponse({ request, response }) {
		if (response.status !== 401 || !session.user) return;
		if (new URL(request.url).pathname.startsWith('/api/v1/auth/')) return;
		setSession(null);
		const here = globalThis.location;
		// signInPath keeps only a path on this site as the returnTo.
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		void goto(signInPath(here.pathname + here.search), { refreshAll: true });
	}
});

// The message to show for a failed call: the API's problem detail when it
// sent one, otherwise the fallback.
export function problemDetail(error: unknown, fallback: string): string {
	if (error && typeof error === 'object' && 'detail' in error && typeof error.detail === 'string') {
		return error.detail || fallback;
	}
	return fallback;
}
