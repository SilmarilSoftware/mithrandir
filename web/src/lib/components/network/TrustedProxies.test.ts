import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import TrustedProxies from './TrustedProxies.svelte';

afterEach(() => vi.unstubAllGlobals());

const privateNetworks = [
	'10.0.0.0/8',
	'172.16.0.0/12',
	'192.168.0.0/16',
	'127.0.0.0/8',
	'fc00::/7',
	'::1'
];

/** saved answers each PUT with the list it was sent, as the API does. */
function saved() {
	return stubApi({
		'PUT /api/v1/admin/trusted-proxies': async (request) => {
			const { proxies } = await request.json();
			return { status: 200, body: { proxies, lockedByEnvironment: false } };
		}
	});
}

const show = (proxies: string[], extra: Record<string, unknown> = {}) =>
	render(TrustedProxies, {
		proxies: { proxies, lockedByEnvironment: false, ...extra } as never
	});

describe('Trusted proxies', () => {
	it('adds and removes a proxy', async () => {
		const seen = saved();
		show([]);
		expect(screen.getByText(/No trusted proxies/)).toBeInTheDocument();

		await fireEvent.input(screen.getByLabelText('Add a proxy'), {
			target: { value: ' 172.18.0.2 ' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Add proxy' }));
		await waitFor(() =>
			expect(screen.getByRole('listitem', { name: '172.18.0.2' })).toBeInTheDocument()
		);
		expect(await seen[0].json()).toEqual({ proxies: ['172.18.0.2'] });
		expect(screen.getByLabelText('Add a proxy')).toHaveValue('');

		await fireEvent.click(screen.getByRole('button', { name: 'Remove 172.18.0.2' }));
		await waitFor(() => expect(screen.queryByRole('listitem', { name: '172.18.0.2' })).toBeNull());
		expect(await seen[1].json()).toEqual({ proxies: [] });
	});

	it('says why an entry was refused', async () => {
		stubApi({
			'PUT /api/v1/admin/trusted-proxies': {
				status: 422,
				body: { detail: 'trusted proxy "proxy.local" is not an IP address or CIDR' }
			}
		});
		show([]);
		await fireEvent.input(screen.getByLabelText('Add a proxy'), {
			target: { value: 'proxy.local' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Add proxy' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('"proxy.local" is not an IP');
	});

	it('offers to add the peer the page came through', async () => {
		const seen = saved();
		show(['10.0.0.1'], { suggestion: '172.18.0.2' });
		expect(screen.getByText(/This page came through/)).toHaveTextContent('172.18.0.2');

		await fireEvent.click(screen.getByRole('button', { name: 'Add 172.18.0.2' }));
		await waitFor(() =>
			expect(screen.getByRole('listitem', { name: '172.18.0.2' })).toBeInTheDocument()
		);
		expect(await seen[0].json()).toEqual({ proxies: ['10.0.0.1', '172.18.0.2'] });
		// The answer has no suggestion now that the peer is trusted.
		expect(screen.queryByText(/This page came through/)).toBeNull();
	});

	it('suggests nothing when there is nothing to suggest', () => {
		show([]);
		expect(screen.queryByText(/This page came through/)).toBeNull();
	});

	it('trusts the private networks in one click and says what that allows', async () => {
		const seen = saved();
		show(['10.0.0.0/8', '203.0.113.5']);
		expect(
			screen.getByText(/Any device on those networks can then set the address/)
		).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: 'Trust private networks' }));
		await waitFor(() =>
			expect(screen.getByRole('listitem', { name: 'fc00::/7' })).toBeInTheDocument()
		);
		expect(await seen[0].json()).toEqual({
			proxies: ['10.0.0.0/8', '203.0.113.5', ...privateNetworks.slice(1)]
		});
		// Once they are all trusted, the choice goes away.
		expect(screen.queryByRole('button', { name: 'Trust private networks' })).toBeNull();
	});

	it('is read-only when the variable sets the list', () => {
		show(['172.16.0.0/12'], { lockedByEnvironment: true, suggestion: '172.18.0.2' });
		const list = screen.getByRole('list', { name: 'Trusted proxies' });
		expect(within(list).getByRole('listitem', { name: '172.16.0.0/12' })).toBeInTheDocument();
		expect(
			screen.getByText(/MITHRANDIR_SERVER_TRUSTED_PROXIES sets this list/)
		).toBeInTheDocument();
		expect(screen.queryByLabelText('Add a proxy')).toBeNull();
		expect(screen.queryByRole('button')).toBeNull();
	});
});
