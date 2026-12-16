import type { components } from '#lib/api/schema.js';

export type SessionUser = components['schemas']['SessionUser'];
export type DemoSession = components['schemas']['DemoSession'];

// The signed-in user, the session's CSRF token and, on the public demo,
// what the demo says about itself, shared by every page. The app layout's
// load sets it from GET /api/v1/auth/session.
export const session = $state<{
	user: SessionUser | null;
	csrfToken: string;
	demo: DemoSession | null;
}>({
	user: null,
	csrfToken: '',
	demo: null
});

export function setSession(
	user: SessionUser | null,
	token = '',
	demo: DemoSession | null = null
): void {
	session.user = user;
	session.csrfToken = token;
	session.demo = demo;
}

export function csrfToken(): string {
	return session.csrfToken;
}
