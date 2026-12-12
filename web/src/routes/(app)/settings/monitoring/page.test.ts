import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import Page from './+page.svelte';

afterEach(() => vi.unstubAllGlobals());

const page = (settings: unknown, failure = '') =>
	render(Page, { data: { settings, failure, database: null } as never });
const token = 'tok-' + 'x'.repeat(39);

describe('Settings > Monitoring', () => {
	it('turns metrics on and shows where to scrape them', async () => {
		const seen = stubApi({
			'PUT /api/v1/admin/metrics-settings': {
				status: 200,
				body: { enabled: true, hasToken: false }
			}
		});
		page({ enabled: false, hasToken: false });
		const on = screen.getByRole('switch', { name: 'Serve metrics at /metrics' });
		expect(on).toHaveAttribute('aria-checked', 'false');

		await fireEvent.click(on);

		await waitFor(() => expect(on).toHaveAttribute('aria-checked', 'true'));
		expect(await seen[0].json()).toEqual({ enabled: true });
		expect(screen.getByTestId('scrape-url')).toHaveTextContent(location.origin + '/metrics');
		const snippet = screen.getByTestId('prometheus-snippet');
		expect(snippet).toHaveTextContent(`targets: ["${location.host}"]`);
		// No token, so no credentials in the job.
		expect(snippet).not.toHaveTextContent('authorization');
	});

	it('shows a new token once, with a copy button, and only hasToken after', async () => {
		const writeText = vi.fn().mockResolvedValue(undefined);
		Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
		stubApi({
			'POST /api/v1/admin/metrics-settings/token': {
				status: 200,
				body: { enabled: true, hasToken: true, token }
			}
		});
		const view = page({ enabled: true, hasToken: false });
		expect(screen.getByText('No token.')).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: 'Make token' }));

		expect(await screen.findByTestId('metrics-token')).toHaveTextContent(token);
		expect(screen.getByText(/won't be shown again/)).toBeInTheDocument();
		expect(screen.getByTestId('prometheus-snippet')).toHaveTextContent(`credentials: ${token}`);
		await fireEvent.click(screen.getByRole('button', { name: 'Copy token' }));
		expect(writeText).toHaveBeenCalledWith(token);
		expect(await screen.findByRole('button', { name: 'Copy token' })).toHaveTextContent('Copied');

		// Opened again later, the page knows only that a token is set.
		view.unmount();
		page({ enabled: true, hasToken: true });
		expect(screen.queryByTestId('metrics-token')).toBeNull();
		expect(screen.queryByText(token, { exact: false })).toBeNull();
		expect(screen.getByText(/A token is set/)).toBeInTheDocument();
		expect(screen.getByTestId('prometheus-snippet')).toHaveTextContent('credentials: <your token>');
		expect(screen.getByRole('button', { name: 'Replace token' })).toBeInTheDocument();
	});

	it('replaces and removes the token', async () => {
		const seen = stubApi({
			'POST /api/v1/admin/metrics-settings/token': {
				status: 200,
				body: { enabled: true, hasToken: true, token }
			},
			'DELETE /api/v1/admin/metrics-settings/token': {
				status: 200,
				body: { enabled: true, hasToken: false }
			}
		});
		page({ enabled: true, hasToken: true });

		await fireEvent.click(screen.getByRole('button', { name: 'Replace token' }));
		expect(await screen.findByTestId('metrics-token')).toHaveTextContent(token);

		await fireEvent.click(screen.getByRole('button', { name: 'Remove token' }));
		expect(await screen.findByText('No token.')).toBeInTheDocument();
		expect(screen.queryByTestId('metrics-token')).toBeNull();
		expect(seen.map((r) => r.method)).toEqual(['POST', 'DELETE']);
	});

	it('says why a change failed', async () => {
		stubApi({
			'PUT /api/v1/admin/metrics-settings': { status: 500, body: { detail: 'database is locked' } }
		});
		page({ enabled: false, hasToken: false });
		await fireEvent.click(screen.getByRole('switch', { name: 'Serve metrics at /metrics' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('database is locked');
	});

	it('says when the settings could not be loaded', () => {
		page(null, 'Could not load the monitoring settings.');
		expect(screen.getByRole('alert')).toHaveTextContent('Could not load the monitoring settings.');
		expect(screen.queryByRole('switch')).toBeNull();
	});
});
