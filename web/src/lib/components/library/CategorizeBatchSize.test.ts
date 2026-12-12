import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import { toasts } from '../ui/toast.svelte';
import CategorizeBatchSize from './CategorizeBatchSize.svelte';

beforeEach(() => {
	toasts.length = 0;
});
afterEach(() => vi.unstubAllGlobals());

describe('CategorizeBatchSize', () => {
	it('offers 5 to 100 collections and saves the pick', async () => {
		const seen = stubApi({
			'PUT /api/v1/admin/categorize-settings': {
				status: 200,
				body: { afterSync: false, batchSize: 10 }
			}
		});
		render(CategorizeBatchSize, { batchSize: 25 });
		const select = screen.getByRole('combobox', { name: 'Suggest at most' }) as HTMLSelectElement;
		expect(select.value).toBe('25');
		expect([...select.options].map((o) => o.text)).toEqual([
			'5 collections',
			'10 collections',
			'15 collections',
			'25 collections',
			'50 collections',
			'100 collections'
		]);

		await fireEvent.change(select, { target: { value: '10' } });

		await waitFor(() => expect(seen).toHaveLength(1));
		expect(await seen[0].json()).toEqual({ batchSize: 10 });
		expect(select.value).toBe('10');
	});

	it('shows a stored size that is not one of the choices', () => {
		render(CategorizeBatchSize, { batchSize: 30 });
		const select = screen.getByRole('combobox', { name: 'Suggest at most' }) as HTMLSelectElement;
		expect(select.value).toBe('30');
		expect(select.selectedOptions[0].text).toBe('30 collections');
	});

	it('says why a change failed and keeps the setting', async () => {
		stubApi({
			'PUT /api/v1/admin/categorize-settings': { status: 500, body: { detail: 'Disk full' } }
		});
		render(CategorizeBatchSize, { batchSize: 25 });
		const select = screen.getByRole('combobox', { name: 'Suggest at most' }) as HTMLSelectElement;
		await fireEvent.change(select, { target: { value: '50' } });
		await waitFor(() => expect(toasts.map((t) => t.message)).toEqual(['Disk full']));
		expect(select.value).toBe('25');
	});
});
