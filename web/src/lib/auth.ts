import { error, redirect } from '@sveltejs/kit';
import { goto } from '$app/navigation';
import { resolve } from '$app/paths';
import { api, joinDemo } from '#lib/api/client.ts';
import { isDemoRefusal } from '#lib/demo.svelte.ts';
import { session, setSession, type SessionUser } from '#lib/session.svelte.ts';
import { signInPath } from '#lib/signin.ts';

// requireSession loads the signed-in user for a page under the app frame. A
// signed-out person is redirected to sign-in, and comes back to url after;
// on the public demo they are signed in where they are.
export async function requireSession(url: URL): Promise<SessionUser> {
	const { data, response } = await api.GET('/api/v1/auth/session');
	if (data) {
		setSession(data.user, data.csrfToken, data.demo ?? null);
		return data.user;
	}
	if (response.status === 401 && (await joinDemo()) && session.user) return session.user;
	setSession(null);
	if (response.status === 401) redirect(307, signInPath(url.pathname + url.search));
	error(response.status, 'Could not load your session');
}

// signOut ends the session on the server and returns to sign-in. The public
// demo refuses, and says why.
export async function signOut(): Promise<void> {
	const { error } = await api.POST('/api/v1/auth/logout');
	if (isDemoRefusal(error?.detail)) return;
	setSession(null);
	await goto(resolve('signin'), { refreshAll: true });
}
