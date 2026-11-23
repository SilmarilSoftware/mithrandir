import createClient from 'openapi-fetch';
import { csrfToken } from '$lib/session.svelte';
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

// The message to show for a failed call: the API's problem detail when it
// sent one, otherwise the fallback.
export function problemDetail(error: unknown, fallback: string): string {
	if (error && typeof error === 'object' && 'detail' in error && typeof error.detail === 'string') {
		return error.detail || fallback;
	}
	return fallback;
}
