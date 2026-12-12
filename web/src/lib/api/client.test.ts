import { beforeEach, describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
import { api } from '#lib/api/client.ts';
import { session, setSession } from '#lib/session.svelte.ts';
import { stubApi } from '#lib/testing/fetch.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const user = { id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' as const };

beforeEach(() => {
	setSession(null);
	vi.mocked(goto).mockReset();
	window.history.replaceState(null, '', '/servers?x=1');
});

describe('a 401 under a signed-in page', () => {
	it('forgets the session and sends the person to sign in, coming back here', async () => {
		setSession(user, 'tok');
		stubApi({ 'GET /api/v1/servers': { status: 401, body: { detail: 'Plex signed you out' } } });
		const { response } = await api.GET('/api/v1/servers');
		expect(response.status).toBe(401);
		expect(session.user).toBeNull();
		expect(goto).toHaveBeenCalledWith('/signin?returnTo=%2Fservers%3Fx%3D1', {
			refreshAll: true
		});
	});

	it('leaves the sign-in calls to their own handling', async () => {
		setSession(user, 'tok');
		stubApi({ 'GET /api/v1/auth/session': { status: 401 } });
		await api.GET('/api/v1/auth/session');
		expect(goto).not.toHaveBeenCalled();
	});

	it('does nothing when nobody was signed in', async () => {
		stubApi({ 'GET /api/v1/servers': { status: 401 } });
		await api.GET('/api/v1/servers');
		expect(goto).not.toHaveBeenCalled();
	});

	it('ignores other errors', async () => {
		setSession(user, 'tok');
		stubApi({ 'GET /api/v1/servers': { status: 502 } });
		await api.GET('/api/v1/servers');
		expect(session.user).toEqual(user);
		expect(goto).not.toHaveBeenCalled();
	});
});
