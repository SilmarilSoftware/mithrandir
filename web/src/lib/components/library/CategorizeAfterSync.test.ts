import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import { toasts } from '../ui/toast.svelte';
import CategorizeAfterSync from './CategorizeAfterSync.svelte';

beforeEach(() => {
	toasts.length = 0;
});
afterEach(() => vi.unstubAllGlobals());

describe('CategorizeAfterSync', () => {
	it('starts off and turns on', async () => {
		const seen = stubApi({
			'PUT /api/v1/admin/categorize-settings': { status: 200, body: { afterSync: true } }
		});
		render(CategorizeAfterSync, { afterSync: false });
		const sw = screen.getByRole('switch', { name: 'Look for new collections after each sync' });
		expect(sw).toHaveAttribute('aria-checked', 'false');

		await fireEvent.click(sw);

		await waitFor(() => expect(sw).toHaveAttribute('aria-checked', 'true'));
		expect(await seen[0].json()).toEqual({ afterSync: true });
	});

	it('says why a change failed and keeps the setting', async () => {
		stubApi({
			'PUT /api/v1/admin/categorize-settings': { status: 500, body: { detail: 'Disk full' } }
		});
		render(CategorizeAfterSync, { afterSync: true });
		const sw = screen.getByRole('switch', { name: 'Look for new collections after each sync' });
		await fireEvent.click(sw);
		await waitFor(() => expect(toasts.map((t) => t.message)).toEqual(['Disk full']));
		expect(sw).toHaveAttribute('aria-checked', 'true');
	});
});
