import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '$lib/testing/fetch';
import AutoAdded from './AutoAdded.svelte';

const addition = {
	id: 'a1',
	outputId: 'o1',
	outputTitle: 'Keaton at His Best',
	libraryId: 'l1',
	itemId: 'i9',
	itemTitle: 'The Navigator',
	itemYear: 1924,
	addedAt: '2026-11-29T18:00:00Z'
};
const undo = 'POST /api/v1/auto-additions/a1/undo';
const job = {
	id: 'j1',
	type: 'output.update',
	status: 'queued',
	attempts: 0,
	progressDone: 0,
	progressTotal: 0
};

afterEach(() => vi.unstubAllGlobals());

describe('AutoAdded', () => {
	it('lists each addition with a link to its collection', () => {
		stubApi({});
		render(AutoAdded, { additions: [addition], onchanged: vi.fn() });
		expect(screen.getByText('Added automatically')).toBeInTheDocument();
		expect(screen.getByText('The Navigator')).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Keaton at His Best' })).toHaveAttribute(
			'href',
			'/libraries/l1/outputs/o1'
		);
	});

	it('undoes an addition and asks Home to reload', async () => {
		const seen = stubApi({ [undo]: { status: 202, body: { job } } });
		const onchanged = vi.fn();
		render(AutoAdded, { additions: [addition], onchanged });
		await fireEvent.click(
			screen.getByRole('button', { name: 'Undo adding The Navigator to Keaton at His Best' })
		);
		await waitFor(() => expect(onchanged).toHaveBeenCalled());
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1);
	});

	it('still reloads when the undo is refused', async () => {
		stubApi({
			[undo]: { status: 409, body: { detail: 'an update of this collection is already running' } }
		});
		const onchanged = vi.fn();
		render(AutoAdded, { additions: [addition], onchanged });
		await fireEvent.click(screen.getByRole('button', { name: /Undo adding/ }));
		await waitFor(() => expect(onchanged).toHaveBeenCalled());
	});
});
