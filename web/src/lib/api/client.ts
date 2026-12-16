import createClient from 'openapi-fetch';
import { goto } from '$app/navigation';
import { isDemoRefusal, showDemoRefusal } from '#lib/demo.svelte.ts';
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

// Responses that change the page whoever made the call. Only a 401 or a
// 403 does any work here; every other response passes straight through.
api.use({
	onResponse({ request, response }) {
		if (response.status === 401) return signedOut(request);
		if (response.status === 403) return refused(response);
	}
});

// A 401 on any call but sign-in itself means the session ended under the
// page, for example because plex.tv refused the account token and the server
// signed the person out everywhere. Forget the session and send them to sign
// in, coming back to this page. The caller still gets its 401.
//
// On the public demo it means the demo started afresh: join the new one and
// read again, so the visitor never notices. A change is not sent twice; its
// caller gets the 401 and the next try works.
async function signedOut(request: Request): Promise<Response | undefined> {
	if (!session.user) return;
	if (new URL(request.url).pathname.startsWith('/api/v1/auth/')) return;
	if (session.demo && (await joinDemo())) {
		if (request.method === 'GET') return globalThis.fetch(new Request(request));
		return;
	}
	setSession(null);
	const here = globalThis.location;
	// signInPath keeps only a path on this site as the returnTo.
	// eslint-disable-next-line svelte/no-navigation-without-resolve
	void goto(signInPath(here.pathname + here.search), { refreshAll: true });
}

// The public demo refuses the changes it keeps the same for everyone with a
// 403 the pop-up explains, whatever page made the call.
async function refused(response: Response): Promise<undefined> {
	const body: unknown = await response
		.clone()
		.json()
		.catch(() => null);
	if (body && typeof body === 'object' && 'detail' in body && isDemoRefusal(body.detail)) {
		showDemoRefusal(body.detail);
	}
}

// The message to show for a failed call: the API's problem detail when it
// sent one, otherwise the fallback. The public demo's refusal has its own
// pop-up, so the caller shows nothing.
export function problemDetail(error: unknown, fallback: string): string {
	if (error && typeof error === 'object' && 'detail' in error && typeof error.detail === 'string') {
		if (isDemoRefusal(error.detail)) return '';
		return error.detail || fallback;
	}
	return fallback;
}

let joining: Promise<boolean> | null = null;

/**
 * Signs a visitor in to the public demo and loads their session, once for
 * any number of callers at a time, and reports whether it did. Anywhere
 * else it does nothing.
 */
export function joinDemo(): Promise<boolean> {
	joining ??= (async () => {
		if (!(await isPublicDemo())) return false;
		const { response } = await api.POST('/api/v1/auth/demo');
		if (!response.ok) return false;
		const { data } = await api.GET('/api/v1/auth/session');
		if (!data) return false;
		setSession(data.user, data.csrfToken, data.demo ?? null);
		return true;
	})().finally(() => (joining = null));
	return joining;
}

/** Whether this is the public demo, where nobody signs in with Plex. */
export async function isPublicDemo(): Promise<boolean> {
	const { data } = await api.GET('/api/v1/setup');
	return data?.publicDemo ?? false;
}
