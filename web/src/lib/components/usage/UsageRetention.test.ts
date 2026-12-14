import { render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { dropdownOptions, pickOption } from '#lib/testing/dropdown.ts';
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
		const select = screen.getByRole('combobox', { name: 'Keep usage for' });
		expect(select).toHaveTextContent('1 year');
		expect(await dropdownOptions(select)).toEqual([
			'3 months',
			'6 months',
			'1 year',
			'2 years',
			'Keep everything'
		]);

		await pickOption(select, '3 months');

		await waitFor(() => expect(seen).toHaveLength(1));
		expect(await seen[0].json()).toEqual({ retentionDays: 90 });
		expect(select).toHaveTextContent('3 months');
	});

	it('says why a change failed and keeps the setting', async () => {
		stubApi({
			'PUT /api/v1/admin/usage-settings': { status: 500, body: { detail: 'Disk full' } }
		});
		render(UsageRetention, { retentionDays: 365 });
		const select = screen.getByRole('combobox', { name: 'Keep usage for' });
		await pickOption(select, 'Keep everything');
		await waitFor(() => expect(toasts.map((t) => t.message)).toEqual(['Disk full']));
		expect(select).toHaveTextContent('1 year');
	});
});
