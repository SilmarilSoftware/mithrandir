import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { setSession } from '#lib/session.svelte.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import PlexWebhook from './PlexWebhook.svelte';

const now = () => new Date('2026-11-29T12:00:00Z');
const path = '/api/v1/webhooks/plex/s3cret';

beforeEach(() =>
	setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok')
);

describe('PlexWebhook', () => {
	it('offers to make a URL when there is none', async () => {
		const seen = stubApi({
			'POST /api/v1/admin/plex-webhook/rotate': { status: 200, body: { path, lastEventAt: null } }
		});
		render(PlexWebhook, { webhook: { path: null, lastEventAt: null }, now });
		expect(screen.getByText(/need Plex Pass/)).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: 'Make webhook URL' }));

		expect(await screen.findByTestId('webhook-url')).toHaveTextContent(location.origin + path);
		expect(screen.getByText(/No event from Plex yet/)).toHaveTextContent('Play anything in Plex');
		expect(seen[0].headers.get('X-CSRF-Token')).toBe('tok');
	});

	it('shows the URL, when the last event arrived, and copies it', async () => {
		const writeText = vi.fn().mockResolvedValue(undefined);
		Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
		stubApi({});
		render(PlexWebhook, {
			webhook: { path, lastEventAt: '2026-11-29T11:58:00Z' },
			now
		});
		expect(screen.getByTestId('webhook-url')).toHaveTextContent(location.origin + path);
		expect(screen.getByText(/Last event from Plex/)).toHaveTextContent('2 minutes ago');
		// Plex sends nothing until the URL is added and the server may send webhooks.
		const steps = screen.getByRole('region', { name: 'Two things to do in Plex' });
		expect(steps).toHaveTextContent('Open Settings › Webhooks, choose Add Webhook');
		expect(steps).toHaveTextContent('open Network under your server, tick Webhooks');

		await fireEvent.click(screen.getByRole('button', { name: 'Copy' }));

		expect(writeText).toHaveBeenCalledWith(location.origin + path);
		expect(await screen.findByRole('button', { name: 'Copied' })).toBeInTheDocument();
	});

	it('rotates to a new URL', async () => {
		stubApi({
			'POST /api/v1/admin/plex-webhook/rotate': {
				status: 200,
				body: { path: '/api/v1/webhooks/plex/fresh', lastEventAt: null }
			}
		});
		render(PlexWebhook, { webhook: { path, lastEventAt: '2026-11-29T11:58:00Z' }, now });

		await fireEvent.click(screen.getByRole('button', { name: 'Rotate' }));

		expect(
			await screen.findByText(location.origin + '/api/v1/webhooks/plex/fresh')
		).toBeInTheDocument();
		expect(screen.getByText(/No event from Plex yet/)).toBeInTheDocument();
	});

	it('says why a rotation failed', async () => {
		stubApi({
			'POST /api/v1/admin/plex-webhook/rotate': {
				status: 500,
				body: { detail: 'database is down' }
			}
		});
		render(PlexWebhook, { webhook: { path: null, lastEventAt: null }, now });

		await fireEvent.click(screen.getByRole('button', { name: 'Make webhook URL' }));

		expect(await screen.findByRole('alert')).toHaveTextContent('database is down');
	});
});
