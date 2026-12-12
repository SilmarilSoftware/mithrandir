import { isRedirect } from '@sveltejs/kit';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
import { requireSession, signOut } from '#lib/auth.ts';
import { session, setSession } from '#lib/session.svelte.ts';
import { stubApi } from '#lib/testing/fetch.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const user = { id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' as const };

beforeEach(() => {
	setSession(null);
	vi.mocked(goto).mockReset();
});

describe('requireSession', () => {
	it('keeps the signed-in user and CSRF token', async () => {
		stubApi({ 'GET /api/v1/auth/session': { status: 200, body: { user, csrfToken: 'tok' } } });
		expect(await requireSession(new URL('http://localhost/servers'))).toEqual(user);
		expect(session.user).toEqual(user);
		expect(session.csrfToken).toBe('tok');
	});

	it('sends a signed-out person to sign-in, coming back to the same page', async () => {
		stubApi({ 'GET /api/v1/auth/session': { status: 401, body: { detail: 'sign in' } } });
		let thrown: unknown;
		try {
			await requireSession(new URL('http://localhost/servers?x=1'));
		} catch (e) {
			thrown = e;
		}
		expect(isRedirect(thrown)).toBe(true);
		expect(thrown).toMatchObject({ status: 307, location: '/signin?returnTo=%2Fservers%3Fx%3D1' });
		expect(session.user).toBeNull();
	});

	it('fails loudly on other errors', async () => {
		stubApi({ 'GET /api/v1/auth/session': { status: 500 } });
		await expect(requireSession(new URL('http://localhost/'))).rejects.toMatchObject({
			status: 500
		});
	});
});

describe('signOut', () => {
	it('ends the session with the CSRF token and goes to sign-in', async () => {
		setSession(user, 'tok');
		const seen = stubApi({ 'POST /api/v1/auth/logout': { status: 204 } });
		await signOut();
		expect(seen[0].headers.get('X-CSRF-Token')).toBe('tok');
		expect(session.user).toBeNull();
		expect(goto).toHaveBeenCalledWith('/signin', { refreshAll: true });
	});
});
