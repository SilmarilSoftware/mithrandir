import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
import { stubApi } from '$lib/testing/fetch';
import SignIn from './SignIn.svelte';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const started = {
	status: 201,
	body: { authUrl: 'https://app.plex.tv/auth#?code=abc', expiresAt: '2026-11-23T20:00:00Z' }
};

function fakePopup() {
	const popup = { location: { href: '' }, close: vi.fn() };
	vi.spyOn(window, 'open').mockReturnValue(popup as unknown as Window);
	return popup;
}

beforeEach(() => vi.mocked(goto).mockReset());

// The sign-in page asks whether signing in sets Mithrandir up.
const setUp = {
	'GET /api/v1/setup': { status: 200, body: { claimed: true, claimableHere: false } }
};
const notSetUp = (claimableHere = true) => ({
	'GET /api/v1/setup': { status: 200, body: { claimed: false, claimableHere } }
});
const startBody = async (seen: Request[]) =>
	seen.find((r) => r.url.endsWith('/auth/plex/start'))!.json();

describe('SignIn', () => {
	it('starts a login, opens Plex, polls and goes to returnTo once approved', async () => {
		const popup = fakePopup();
		const seen = stubApi({
			...setUp,
			'POST /api/v1/auth/plex/start': started,
			'POST /api/v1/auth/plex/poll': [
				{ status: 202, body: { status: 'pending' } },
				{ status: 200, body: { status: 'signedIn', returnTo: '/servers' } }
			]
		});
		render(SignIn, { kind: 'login', returnTo: '/servers', pollMs: 0 });

		await fireEvent.click(screen.getByRole('button', { name: 'Sign in with Plex' }));

		await waitFor(() => expect(goto).toHaveBeenCalledWith('/servers', { invalidateAll: true }));
		expect(await startBody(seen)).toEqual({ kind: 'login', returnTo: '/servers' });
		expect(popup.location.href).toBe('https://app.plex.tv/auth#?code=abc');
		expect(popup.close).toHaveBeenCalled();
		expect(seen.filter((r) => r.url.endsWith('/poll'))).toHaveLength(2);
	});

	it('opens a demo sign-in page given as a path on this site', async () => {
		const popup = fakePopup();
		stubApi({
			...setUp,
			'POST /api/v1/auth/plex/start': {
				status: 201,
				body: { authUrl: '/demo/plex/auth#?code=abc', expiresAt: '2026-11-23T20:00:00Z' }
			},
			'POST /api/v1/auth/plex/poll': { status: 200, body: { status: 'signedIn', returnTo: '/' } }
		});
		render(SignIn, { kind: 'login', pollMs: 0 });

		await fireEvent.click(screen.getByRole('button', { name: 'Sign in with Plex' }));

		await waitFor(() => expect(goto).toHaveBeenCalled());
		expect(popup.location.href).toBe(`${window.location.origin}/demo/plex/auth#?code=abc`);
	});

	it('sets Mithrandir up when nobody has yet', async () => {
		fakePopup();
		const seen = stubApi({
			...notSetUp(),
			'POST /api/v1/auth/plex/start': started,
			'POST /api/v1/auth/plex/poll': { status: 200, body: { status: 'signedIn', returnTo: '/' } }
		});
		render(SignIn, { kind: 'login', pollMs: 0 });
		expect(await screen.findByRole('heading', { name: 'Set up Mithrandir' })).toBeInTheDocument();
		expect(screen.getByText(/the Plex account that owns your Plex server/)).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: 'Sign in with Plex' }));

		await waitFor(() => expect(goto).toHaveBeenCalledWith('/', { invalidateAll: true }));
		expect(await startBody(seen)).toEqual({ kind: 'login', returnTo: '/' });
	});

	it('sends setup to the IP address at a public name', async () => {
		stubApi(notSetUp(false));
		render(SignIn, { kind: 'login' });
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'Open Mithrandir at its IP address to set it up'
		);
		expect(screen.queryByRole('button', { name: 'Sign in with Plex' })).toBeNull();
		expect(screen.queryByRole('link', { name: 'Go to sign in' })).toBeNull();
	});

	it('explains that only the Plex server owner can set Mithrandir up', async () => {
		fakePopup();
		stubApi({
			...notSetUp(),
			'POST /api/v1/auth/plex/start': started,
			'POST /api/v1/auth/plex/poll': {
				status: 403,
				body: { detail: 'server_owner_required: sign in with the owner' }
			}
		});
		render(SignIn, { kind: 'login', pollMs: 0 });
		await screen.findByRole('heading', { name: 'Set up Mithrandir' });

		await fireEvent.click(screen.getByRole('button', { name: 'Sign in with Plex' }));

		expect(await screen.findByRole('alert')).toHaveTextContent(
			'This Plex account doesn’t own a Plex server'
		);
		expect(goto).not.toHaveBeenCalled();
		expect(screen.getByRole('button', { name: 'Sign in with Plex' })).toBeEnabled();
	});

	it('claims an invitation as a member', async () => {
		fakePopup();
		const seen = stubApi({
			...setUp,
			'POST /api/v1/auth/plex/start': started,
			'POST /api/v1/auth/plex/poll': { status: 200, body: { status: 'signedIn', returnTo: '/' } }
		});
		render(SignIn, { kind: 'member', capability: 'inv-1', pollMs: 0 });
		expect(screen.getByRole('heading', { name: 'Accept your invitation' })).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: 'Sign in with Plex' }));

		await waitFor(() => expect(goto).toHaveBeenCalled());
		expect(await startBody(seen)).toEqual({ kind: 'member', capability: 'inv-1', returnTo: '/' });
	});

	it('says so when a link has no capability, without offering sign-in', () => {
		stubApi({});
		render(SignIn, { kind: 'member', capability: '' });
		expect(screen.getByRole('alert')).toHaveTextContent('This link is incomplete');
		expect(screen.queryByRole('button', { name: 'Sign in with Plex' })).toBeNull();
		expect(screen.getByRole('link', { name: 'Go to sign in' })).toHaveAttribute('href', '/signin');
	});

	it('explains a used or expired link', async () => {
		const popup = fakePopup();
		stubApi({
			...setUp,
			'POST /api/v1/auth/plex/start': { status: 404, body: { detail: 'no such link' } }
		});
		render(SignIn, { kind: 'member', capability: 'old', pollMs: 0 });

		await fireEvent.click(screen.getByRole('button', { name: 'Sign in with Plex' }));

		expect(await screen.findByRole('alert')).toHaveTextContent(
			'This link has expired or was already used'
		);
		expect(screen.getByRole('alert')).toHaveTextContent('Ask your admin for a new invitation');
		expect(popup.close).toHaveBeenCalled();
		expect(goto).not.toHaveBeenCalled();
		// Trying the same link again cannot work, so the page offers sign-in instead.
		expect(screen.queryByRole('button', { name: 'Sign in with Plex' })).toBeNull();
		expect(screen.getByRole('link', { name: 'Go to sign in' })).toHaveAttribute('href', '/signin');
	});

	it('tells a member with a used invitation to ask their admin', async () => {
		fakePopup();
		stubApi({
			...setUp,
			'POST /api/v1/auth/plex/start': { status: 404, body: { detail: 'no such link' } }
		});
		render(SignIn, { kind: 'member', capability: 'old', pollMs: 0 });

		await fireEvent.click(screen.getByRole('button', { name: 'Sign in with Plex' }));

		expect(await screen.findByRole('alert')).toHaveTextContent(
			'Ask your admin for a new invitation'
		);
	});

	it('shows that it is waiting for approval on Plex', async () => {
		fakePopup();
		stubApi({
			...setUp,
			'POST /api/v1/auth/plex/start': started,
			'POST /api/v1/auth/plex/poll': { status: 202, body: { status: 'pending' } }
		});
		render(SignIn, { kind: 'login', pollMs: 60_000 });

		await fireEvent.click(screen.getByRole('button', { name: 'Sign in with Plex' }));

		expect(await screen.findByRole('status')).toHaveTextContent(
			'Waiting for you to approve the sign-in on Plex'
		);
		expect(screen.queryByRole('button', { name: 'Sign in with Plex' })).toBeNull();
	});

	it('lets the person try again when the sign-in cannot start', async () => {
		fakePopup();
		stubApi({
			...setUp,
			'POST /api/v1/auth/plex/start': { status: 500, body: { detail: 'boom' } }
		});
		render(SignIn, { kind: 'login', pollMs: 0 });

		await fireEvent.click(screen.getByRole('button', { name: 'Sign in with Plex' }));

		expect(await screen.findByRole('alert')).toHaveTextContent('could not start a Plex sign-in');
		expect(screen.getByRole('button', { name: 'Sign in with Plex' })).toBeEnabled();
	});

	it('explains a Plex account with no Mithrandir user', async () => {
		fakePopup();
		stubApi({
			...setUp,
			'POST /api/v1/auth/plex/start': started,
			'POST /api/v1/auth/plex/poll': { status: 403, body: { detail: 'no user' } }
		});
		render(SignIn, { kind: 'login', pollMs: 0 });

		await fireEvent.click(screen.getByRole('button', { name: 'Sign in with Plex' }));

		expect(await screen.findByRole('alert')).toHaveTextContent('ask your admin for an invitation');
		expect(goto).not.toHaveBeenCalled();
		// The person can try again.
		expect(screen.getByRole('button', { name: 'Sign in with Plex' })).toBeEnabled();
	});

	it('offers a link to Plex when the browser blocks the new window', async () => {
		vi.spyOn(window, 'open').mockReturnValue(null);
		stubApi({
			...setUp,
			'POST /api/v1/auth/plex/start': started,
			'POST /api/v1/auth/plex/poll': { status: 202, body: { status: 'pending' } }
		});
		render(SignIn, { kind: 'login', pollMs: 60_000 });

		await fireEvent.click(screen.getByRole('button', { name: 'Sign in with Plex' }));

		expect(await screen.findByRole('link', { name: 'Open Plex to approve' })).toHaveAttribute(
			'href',
			'https://app.plex.tv/auth#?code=abc'
		);
	});
});
