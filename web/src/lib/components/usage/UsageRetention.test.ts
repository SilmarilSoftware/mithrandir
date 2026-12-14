import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import { toasts } from '../ui/toast.svelte';
import UsageRetention from './UsageRetention.svelte';

beforeEach(() => {
	toasts.length = 0;
});
afterEach(() => vi.unstubAllGlobals());

describe('UsageRetention', () => {
	it('offers 3 months to 2 years or everything, and saves the pick in days', async () => {
		const seen = stubApi({
			'PUT /api/v1/admin/usage-settings': { status: 200, body: { retentionDays: 90 } }
		});
		render(UsageRetention, { retentionDays: 365 });
		const select = screen.getByRole('combobox', { name: 'Keep usage for' }) as HTMLSelectElement;
		expect(select.value).toBe('365');
		expect([...select.options].map((o) => o.text)).toEqual([
			'3 months',
			'6 months',
			'1 year',
			'2 years',
			'Keep everything'
		]);

		await fireEvent.change(select, { target: { value: '90' } });

		await waitFor(() => expect(seen).toHaveLength(1));
		expect(await seen[0].json()).toEqual({ retentionDays: 90 });
		expect(select.value).toBe('90');
	});

	it('says why a change failed and keeps the setting', async () => {
		stubApi({
			'PUT /api/v1/admin/usage-settings': { status: 500, body: { detail: 'Disk full' } }
		});
		render(UsageRetention, { retentionDays: 365 });
		const select = screen.getByRole('combobox', { name: 'Keep usage for' }) as HTMLSelectElement;
		await fireEvent.change(select, { target: { value: '0' } });
		await waitFor(() => expect(toasts.map((t) => t.message)).toEqual(['Disk full']));
		expect(select.value).toBe('365');
	});
});
