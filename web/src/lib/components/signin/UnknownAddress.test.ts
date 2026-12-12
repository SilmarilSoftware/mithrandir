import { render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import UnknownAddress from './UnknownAddress.svelte';

afterEach(() => vi.unstubAllGlobals());

describe('UnknownAddress', () => {
	it('tells a visitor at an unlisted address to ask an admin', async () => {
		const seen = stubApi({
			'GET /api/v1/auth/address': { status: 200, body: { addressKnown: false } }
		});
		render(UnknownAddress, { origin: 'http://nas:8080' });
		expect(await screen.findByRole('alert')).toHaveTextContent(
			"This address isn't set up for Mithrandir. Ask an admin to add it in Settings > Network."
		);
		expect(new URL(seen[0].url).searchParams.get('origin')).toBe('http://nas:8080');
	});

	it('says nothing at a known address', async () => {
		const seen = stubApi({
			'GET /api/v1/auth/address': { status: 200, body: { addressKnown: true } }
		});
		render(UnknownAddress);
		await waitFor(() => expect(seen).toHaveLength(1));
		expect(screen.queryByRole('alert')).toBeNull();
	});
});
