import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import Page from './+page.svelte';

afterEach(() => vi.unstubAllGlobals());

const here = window.location.origin;
const proxy = 'https://mithrandir.example.com';
const noProxies = { proxies: [], lockedByEnvironment: false };
const page = (
	addresses: unknown,
	failure = '',
	proxies: unknown = noProxies,
	proxiesFailure = ''
) => render(Page, { data: { addresses, failure, proxies, proxiesFailure } as never });

describe('Settings > Network', () => {
	it('lists the addresses, marks this one, adds and removes another', async () => {
		const seen = stubApi({
			'POST /api/v1/admin/addresses': {
				status: 200,
				body: { addresses: [{ origin: here }, { origin: proxy }], lockedByEnvironment: false }
			},
			'DELETE /api/v1/admin/addresses': {
				status: 200,
				body: { addresses: [{ origin: here }], lockedByEnvironment: false }
			}
		});
		page({ addresses: [{ origin: here }], lockedByEnvironment: false });
		const list = screen.getByRole('list', { name: 'Addresses' });
		expect(within(list).getByText('This address')).toBeInTheDocument();
		// The address in use, and the only one, has no Remove.
		expect(within(list).queryByRole('button')).toBeNull();

		await fireEvent.input(screen.getByLabelText('Add an address'), { target: { value: proxy } });
		await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
		await waitFor(() => expect(screen.getByRole('listitem', { name: proxy })).toBeInTheDocument());
		expect(await seen[0].json()).toEqual({ origin: proxy });

		await fireEvent.click(screen.getByRole('button', { name: `Remove ${proxy}` }));
		await waitFor(() => expect(screen.queryByRole('listitem', { name: proxy })).toBeNull());
		expect(new URL(seen[1].url).searchParams.get('origin')).toBe(proxy);
	});

	it('says why an address was refused', async () => {
		stubApi({
			'POST /api/v1/admin/addresses': {
				status: 422,
				body: {
					detail: 'the address must use HTTPS, except plain HTTP on a home network address'
				}
			}
		});
		page({ addresses: [{ origin: here }], lockedByEnvironment: false });
		await fireEvent.input(screen.getByLabelText('Add an address'), {
			target: { value: 'http://mithrandir.example.com' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Add' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('must use HTTPS');
	});

	it('marks a plain-HTTP address not encrypted', () => {
		const lan = 'http://192.168.1.10:8080';
		page({ addresses: [{ origin: proxy }, { origin: lan }], lockedByEnvironment: false });
		const item = screen.getByRole('listitem', { name: lan });
		expect(within(item).getByText('Not encrypted')).toBeInTheDocument();
		expect(within(item).getByText(/Anyone on your network can read/)).toBeInTheDocument();
		expect(
			within(screen.getByRole('listitem', { name: proxy })).queryByText('Not encrypted')
		).toBeNull();
	});

	it('is read-only when the variable sets the address', () => {
		page({ addresses: [{ origin: proxy }], lockedByEnvironment: true });
		expect(screen.getByRole('listitem', { name: proxy })).toBeInTheDocument();
		expect(screen.getByText(/MITHRANDIR_SERVER_PUBLIC_URL sets this address/)).toBeInTheDocument();
		expect(screen.queryByLabelText('Add an address')).toBeNull();
		const card = screen.getByRole('list', { name: 'Addresses' }).closest('section')!;
		expect(within(card as HTMLElement).queryByRole('button')).toBeNull();
	});

	it('says when the addresses could not be loaded', () => {
		page(null, 'Could not load the addresses.');
		expect(screen.getByRole('alert')).toHaveTextContent('Could not load the addresses.');
		expect(screen.queryByRole('list')).toBeNull();
	});

	it('shows the trusted proxies below the addresses', () => {
		page({ addresses: [{ origin: here }], lockedByEnvironment: false }, '', {
			proxies: ['172.18.0.2'],
			lockedByEnvironment: false
		});
		expect(screen.getByRole('heading', { name: 'Trusted proxies' })).toBeInTheDocument();
		expect(screen.getByRole('listitem', { name: '172.18.0.2' })).toBeInTheDocument();
	});

	it('says when the trusted proxies could not be loaded', () => {
		page(
			{ addresses: [{ origin: here }], lockedByEnvironment: false },
			'',
			null,
			'Could not load the trusted proxies.'
		);
		expect(screen.getByRole('alert')).toHaveTextContent('Could not load the trusted proxies.');
		expect(screen.getByRole('list', { name: 'Addresses' })).toBeInTheDocument();
	});
});
