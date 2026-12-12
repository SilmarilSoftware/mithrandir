import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import { toasts } from '../ui/toast.svelte';
import SyncSchedule from './SyncSchedule.svelte';

beforeEach(() => {
	toasts.length = 0;
});
afterEach(() => vi.unstubAllGlobals());

describe('SyncSchedule', () => {
	it('offers off and every 1, 3, 6, 12 or 24 hours, and saves the pick in seconds', async () => {
		const seen = stubApi({
			'PUT /api/v1/admin/sync-settings': { status: 200, body: { intervalSeconds: 3600 } }
		});
		render(SyncSchedule, { intervalSeconds: 6 * 3600 });
		const select = screen.getByRole('combobox', { name: 'Sync with Plex' }) as HTMLSelectElement;
		expect(select.value).toBe(String(6 * 3600));
		expect([...select.options].map((o) => o.text)).toEqual([
			'Off',
			'Every hour',
			'Every 3 hours',
			'Every 6 hours',
			'Every 12 hours',
			'Every 24 hours'
		]);

		await fireEvent.change(select, { target: { value: '3600' } });

		await waitFor(() => expect(seen).toHaveLength(1));
		expect(await seen[0].json()).toEqual({ intervalSeconds: 3600 });
		expect(select.value).toBe('3600');
	});

	it('turns the schedule off', async () => {
		const seen = stubApi({
			'PUT /api/v1/admin/sync-settings': { status: 200, body: { intervalSeconds: 0 } }
		});
		render(SyncSchedule, { intervalSeconds: 3600 });
		const select = screen.getByRole('combobox', { name: 'Sync with Plex' }) as HTMLSelectElement;
		await fireEvent.change(select, { target: { value: '0' } });
		await waitFor(() => expect(seen).toHaveLength(1));
		expect(await seen[0].json()).toEqual({ intervalSeconds: 0 });
	});

	it('shows a stored interval that is not one of the choices', () => {
		render(SyncSchedule, { intervalSeconds: 2 * 3600 });
		const select = screen.getByRole('combobox', { name: 'Sync with Plex' }) as HTMLSelectElement;
		expect(select.value).toBe(String(2 * 3600));
		expect(select.selectedOptions[0].text).toBe('Every 2 hours');
	});

	it('says why a change failed and keeps the setting', async () => {
		stubApi({
			'PUT /api/v1/admin/sync-settings': { status: 500, body: { detail: 'Disk full' } }
		});
		render(SyncSchedule, { intervalSeconds: 6 * 3600 });
		const select = screen.getByRole('combobox', { name: 'Sync with Plex' }) as HTMLSelectElement;
		await fireEvent.change(select, { target: { value: '0' } });
		await waitFor(() => expect(toasts.map((t) => t.message)).toEqual(['Disk full']));
		expect(select.value).toBe(String(6 * 3600));
	});
});
