import type { components } from '#lib/api/schema.js';

export type SessionUser = components['schemas']['SessionUser'];

// The signed-in user and the session's CSRF token, shared by every page. The
// app layout's load sets it from GET /api/v1/auth/session.
export const session = $state<{ user: SessionUser | null; csrfToken: string }>({
	user: null,
	csrfToken: ''
});

export function setSession(user: SessionUser | null, token = ''): void {
	session.user = user;
	session.csrfToken = token;
}

export function csrfToken(): string {
	return session.csrfToken;
}
