import { beforeEach, describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
import { api, checkDemo, problemDetail } from '#lib/api/client.ts';
import { demoRefusal } from '#lib/demo.svelte.ts';
import { session, setSession } from '#lib/session.svelte.ts';
import { stubApi } from '#lib/testing/fetch.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const user = { id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' as const };

beforeEach(() => {
	setSession(null);
	vi.mocked(goto).mockReset();
	window.history.replaceState(null, '', '/servers?x=1');
	demoRefusal.open = false;
	demoRefusal.message = '';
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
		stubApi({
			'GET /api/v1/servers': { status: 401 },
			'GET /api/v1/setup': { status: 200, body: { publicDemo: false } }
		});
		const { response } = await api.GET('/api/v1/servers');
		expect(response.status).toBe(401);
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

describe("the public demo's refusal", () => {
	it('opens the demo-mode pop-up and leaves the caller nothing to show', async () => {
		setSession(user, 'tok');
		const detail = 'demo_mode: this is turned off in the demo';
		stubApi({ 'POST /api/v1/auth/logout': { status: 403, body: { detail } } });
		const { error, response } = await api.POST('/api/v1/auth/logout');
		expect(response.status).toBe(403);
		expect(demoRefusal).toEqual({ open: true, message: 'This is turned off in the demo.' });
		expect(problemDetail(error, 'Could not sign out')).toBe('');
		expect(session.user).toEqual(user);
	});

	it('leaves other 403s to the caller', async () => {
		setSession(user, 'tok');
		stubApi({ 'GET /api/v1/servers': { status: 403, body: { detail: 'not allowed' } } });
		const { error } = await api.GET('/api/v1/servers');
		expect(demoRefusal.open).toBe(false);
		expect(problemDetail(error, 'fallback')).toBe('not allowed');
	});
});

describe('a 401 on the public demo', () => {
	const demo = { resetsAt: '2026-12-16T03:00:00Z', prompts: [] };
	const fresh = { ...demo, resetsAt: '2026-12-16T04:00:00Z' };
	const rejoin = (extra: Parameters<typeof stubApi>[0]) =>
		stubApi({
			'GET /api/v1/setup': { status: 200, body: { publicDemo: true } },
			'POST /api/v1/auth/demo': { status: 204 },
			'GET /api/v1/auth/session': { status: 200, body: { user, csrfToken: 'new', demo: fresh } },
			...extra
		});

	it('joins the fresh demo once and starts again from Home', async () => {
		setSession(user, 'old', demo);
		const seen = rejoin({ 'GET /api/v1/servers': { status: 401 } });
		const replies = await Promise.all([api.GET('/api/v1/servers'), api.GET('/api/v1/servers')]);
		expect(replies.map((r) => r.response.status)).toEqual([401, 401]);
		expect(session).toMatchObject({ user, csrfToken: 'new', demo: fresh });
		expect(seen.filter((r) => r.url.endsWith('/api/v1/auth/demo'))).toHaveLength(1);
		expect(goto).toHaveBeenCalledTimes(1);
		expect(goto).toHaveBeenCalledWith('/', { invalidateAll: true });
	});

	it('never sends a change twice', async () => {
		setSession(user, 'old', demo);
		const seen = rejoin({ 'DELETE /api/v1/outputs/o1': { status: 401 } });
		const { response } = await api.DELETE('/api/v1/outputs/{id}', {
			params: { path: { id: 'o1' } }
		});
		expect(response.status).toBe(401);
		expect(seen.filter((r) => r.method === 'DELETE')).toHaveLength(1);
		expect(session.user).toEqual(user);
	});

	it("signs a visitor in when a page's read beats the demo sign-in, and reads again", async () => {
		const seen = rejoin({
			'GET /api/v1/servers': [{ status: 401 }, { status: 200, body: { servers: [] } }]
		});
		const { data } = await api.GET('/api/v1/servers');
		expect(data).toEqual({ servers: [] });
		expect(session).toMatchObject({ user, demo: fresh });
		expect(seen.filter((r) => r.url.endsWith('/api/v1/auth/demo'))).toHaveLength(1);
		expect(goto).not.toHaveBeenCalled();
	});

	it('reads again, without joining again, when the read went out before the join', async () => {
		let release = () => {};
		const held = new Promise<void>((r) => (release = r));
		const seen = rejoin({
			'GET /api/v1/servers': [{ status: 401 }, { status: 200, body: { servers: [] } }],
			'GET /api/v1/libraries': async () => {
				await held;
				return { status: 401 };
			}
		});
		const late = api.GET('/api/v1/libraries');
		await api.GET('/api/v1/servers');
		release();
		await late;
		expect(seen.filter((r) => r.url.endsWith('/api/v1/auth/demo'))).toHaveLength(1);
		expect(seen.filter((r) => r.url.endsWith('/api/v1/libraries'))).toHaveLength(2);
		expect(goto).not.toHaveBeenCalled();
	});

	it('checks the session when an event stream drops, and joins a fresh demo', async () => {
		setSession(user, 'old', demo);
		const seen = rejoin({
			'GET /api/v1/auth/session': [
				{ status: 401 },
				{ status: 200, body: { user, csrfToken: 'new', demo: fresh } }
			]
		});
		await Promise.all([checkDemo(), checkDemo()]);
		expect(seen.filter((r) => r.url.endsWith('/api/v1/auth/demo'))).toHaveLength(1);
		expect(goto).toHaveBeenCalledWith('/', { invalidateAll: true });
	});

	it('leaves a live demo session alone, and checks nothing elsewhere', async () => {
		setSession(user, 'tok', demo);
		const seen = rejoin({});
		await checkDemo();
		expect(seen.map((r) => new URL(r.url).pathname)).toEqual(['/api/v1/auth/session']);
		setSession(user, 'tok');
		await checkDemo();
		expect(seen).toHaveLength(1);
		expect(goto).not.toHaveBeenCalled();
	});
});
