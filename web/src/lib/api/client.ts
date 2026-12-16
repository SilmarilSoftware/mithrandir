import createClient from 'openapi-fetch';
import { goto } from '$app/navigation';
import { resolve } from '$app/paths';
import { isDemoRefusal, showDemoRefusal } from '#lib/demo.svelte.ts';
import { csrfToken, session, setSession } from '#lib/session.svelte.ts';
import { signInPath } from '#lib/signin.ts';
import type { components, paths } from './schema';

const unsafe = new Set(['POST', 'PUT', 'PATCH', 'DELETE']);

// The typed client for the Go API. Types come from api/openapi.json through
// openapi-typescript (`make gen`); never edit schema.d.ts by hand. The base
// URL is this page's origin, and `fetch` is looked up on each call so unit
// tests (where Request needs an absolute URL) can stub it.
export const api = createClient<paths>({
	baseUrl: globalThis.location?.origin ?? '',
	fetch: (request) => globalThis.fetch(request)
});

// How many times this page has joined the public demo, and the count each
// request went out under: a 401 for a request sent before the latest join
// says nothing about the session now.
let joins = 0;
const sentIn = new WeakMap<Request, number>();

// Every unsafe request carries the session's CSRF token once there is one.
api.use({
	onRequest({ request }) {
		const token = csrfToken();
		if (token && unsafe.has(request.method)) request.headers.set('X-CSRF-Token', token);
		sentIn.set(request, joins);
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
// On the public demo, a page's own read can beat the sign-in of a visitor
// who just arrived: it joins the demo, or waits for the join under way, and
// reads again. A 401 for someone already in the demo means it started
// afresh: joinDemo joins the new one and starts again from Home. A change
// is never sent twice.
async function signedOut(request: Request): Promise<Response | undefined> {
	if (new URL(request.url).pathname.startsWith('/api/v1/auth/')) return;
	const read = request.method === 'GET';
	if (sentIn.get(request) !== joins) return read ? readAgain(request) : undefined;
	if (!session.user) return read && (await joinDemo()) ? readAgain(request) : undefined;
	if (session.demo && (await joinDemo())) return;
	setSession(null);
	const here = globalThis.location;
	// signInPath keeps only a path on this site as the returnTo.
	// eslint-disable-next-line svelte/no-navigation-without-resolve
	void goto(signInPath(here.pathname + here.search), { refreshAll: true });
}

// The public demo refuses the changes it keeps the same for everyone with a
// 403 the pop-up explains, whatever page made the call. Any other 403 on the
// demo most likely means another tab joined a fresh demo, which changed the
// CSRF token under this one: catch up with it.
async function refused(response: Response): Promise<undefined> {
	const body: unknown = await response
		.clone()
		.json()
		.catch(() => null);
	if (body && typeof body === 'object' && 'detail' in body && isDemoRefusal(body.detail)) {
		showDemoRefusal(body.detail);
	} else if (session.demo) void checkDemo();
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
 * any number of callers at a time, and reports whether it did. A session
 * another tab already joined is shared rather than replaced. Anywhere else
 * it does nothing.
 */
export function joinDemo(): Promise<boolean> {
	joining ??= (async () => {
		if (!(await isPublicDemo().catch(() => false))) return false;
		let { data } = await api.GET('/api/v1/auth/session');
		if (!data) {
			const { response } = await api.POST('/api/v1/auth/demo');
			if (!response.ok) return false;
			({ data } = await api.GET('/api/v1/auth/session'));
			if (!data) return false;
		}
		joins++;
		catchUp(data);
		return true;
	})().finally(() => (joining = null));
	return joining;
}

let checking: Promise<void> | null = null;

/**
 * On the public demo, checks the session when something hints the demo
 * changed under the page, such as an event stream that dropped, which
 * cannot say why: catches up with a session another tab joined, or joins
 * a fresh demo. Anywhere else it does nothing.
 */
export function checkDemo(): Promise<void> {
	if (!session.demo) return Promise.resolve();
	checking ??= (async () => {
		const { data, response } = await api.GET('/api/v1/auth/session');
		if (data) catchUp(data);
		else if (response.status === 401) await joinDemo();
	})()
		.catch(() => {})
		.finally(() => (checking = null));
	return checking;
}

// catchUp takes the demo session there is now. A visitor who was in an
// earlier demo finds it started afresh: whatever the open page shows is
// gone, so they start again from Home, and the app layout redraws the page
// for the new demo.
function catchUp(data: components['schemas']['SessionOutputBody']): void {
	const before = session.demo?.resetsAt;
	setSession(data.user, data.csrfToken, data.demo ?? null);
	if (before && before !== data.demo?.resetsAt) void goto(resolve(''), { invalidateAll: true });
}

// readAgain sends a read once more, under the session there is now.
const readAgain = (request: Request) => globalThis.fetch(new Request(request));

/** Whether this is the public demo, where nobody signs in with Plex. */
export async function isPublicDemo(): Promise<boolean> {
	const { data } = await api.GET('/api/v1/setup');
	return data?.publicDemo ?? false;
}
