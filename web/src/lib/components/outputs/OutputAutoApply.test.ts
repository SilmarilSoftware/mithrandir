import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { OutputDetail } from '#lib/outputs/drift.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import OutputAutoApply from './OutputAutoApply.svelte';

const put = 'PUT /api/v1/libraries/l1/outputs/o1/auto-apply';
const now = () => new Date('2026-11-29T12:00:00Z');
const output = (over: Partial<OutputDetail> = {}) =>
	({
		id: 'o1',
		libraryId: 'l1',
		kind: 'collection',
		title: 'Marvel',
		autoApply: false,
		autoApplySetAt: null,
		...over
	}) as OutputDetail;
const name = 'Add new movies that fit automatically';

afterEach(() => vi.unstubAllGlobals());

describe('OutputAutoApply', () => {
	it('turns the rule on, says what it does and reloads', async () => {
		const seen = stubApi({ [put]: { status: 200, body: output({ autoApply: true }) } });
		const onsaved = vi.fn();
		render(OutputAutoApply, { output: output(), onsaved, now });
		expect(screen.getByText(/every addition can be undone/i)).toBeInTheDocument();
		const toggle = screen.getByRole('switch', { name });
		expect(toggle).toHaveAttribute('aria-checked', 'false');
		await fireEvent.click(toggle);
		await vi.waitFor(() => expect(onsaved).toHaveBeenCalledOnce());
		expect(await seen[0].json()).toEqual({ enabled: true });
		expect(screen.getByRole('switch', { name })).toHaveAttribute('aria-checked', 'true');
	});

	it('turns the rule off', async () => {
		const seen = stubApi({ [put]: { status: 200, body: output() } });
		render(OutputAutoApply, {
			output: output({ autoApply: true, autoApplySetAt: '2026-11-29T11:00:00Z' }),
			onsaved: vi.fn(),
			now
		});
		expect(screen.getByText('1 hour ago').closest('p')).toHaveTextContent('Turned on 1 hour ago.');
		await fireEvent.click(screen.getByRole('switch', { name }));
		await vi.waitFor(() => expect(seen).toHaveLength(1));
		expect(await seen[0].json()).toEqual({ enabled: false });
	});

	it('follows a reloaded output after a change was saved', async () => {
		stubApi({ [put]: { status: 200, body: output({ autoApply: true }) } });
		const { rerender } = render(OutputAutoApply, { output: output(), onsaved: vi.fn(), now });
		await fireEvent.click(screen.getByRole('switch', { name }));
		await vi.waitFor(() =>
			expect(screen.getByRole('switch', { name })).toHaveAttribute('aria-checked', 'true')
		);
		await rerender({
			output: output({ autoApplyOff: { reason: 'drifted', at: '2026-11-29T11:58:00Z' } })
		});
		expect(screen.getByRole('switch', { name })).toHaveAttribute('aria-checked', 'false');
		expect(screen.getByRole('status')).toHaveTextContent(
			'Turned off 2 minutes ago because someone changed this collection in Plex.'
		);
	});

	it('says why the rule turned itself off', () => {
		stubApi({});
		render(OutputAutoApply, {
			output: output({ autoApplyOff: { reason: 'drifted', at: '2026-11-29T11:58:00Z' } }),
			onsaved: vi.fn(),
			now
		});
		expect(screen.getByRole('status')).toHaveTextContent(
			'Turned off 2 minutes ago because someone changed this collection in Plex.'
		);
	});

	it('says why it could not change the rule and leaves the switch as it was', async () => {
		stubApi({
			[put]: {
				status: 409,
				body: { detail: 'server_owner_required: Plex does not report you as the server owner' }
			}
		});
		const onsaved = vi.fn();
		render(OutputAutoApply, { output: output(), onsaved, now });
		await fireEvent.click(screen.getByRole('switch', { name }));
		await vi.waitFor(() =>
			expect(screen.getByRole('alert')).toHaveTextContent('Plex does not report you')
		);
		expect(screen.getByRole('switch', { name })).toHaveAttribute('aria-checked', 'false');
		expect(onsaved).not.toHaveBeenCalled();
	});
});
