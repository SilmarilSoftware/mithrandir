import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import { toasts } from '../ui/toast.svelte';
import ChatDebugSettings from './ChatDebugSettings.svelte';

const now = () => new Date('2026-12-13T04:00:00Z');
const snapshot = (id: string, title: string, turnCount: number) => ({
	id,
	conversationId: 'c1',
	messageId: 'm1',
	title,
	turnCount,
	createdAt: '2026-12-13T03:58:00Z'
});
const snapshots = [snapshot('s2', 'Old comedies', 3), snapshot('s1', 'Heist films', 1)];

beforeEach(() => {
	toasts.length = 0;
});
afterEach(() => vi.unstubAllGlobals());

describe('ChatDebugSettings', () => {
	it('turns the Debug button on', async () => {
		const seen = stubApi({
			'PUT /api/v1/admin/chat-debug': { status: 200, body: { enabled: true } }
		});
		render(ChatDebugSettings, { enabled: false, snapshots: [], now });
		const toggle = screen.getByRole('switch', { name: 'Debug button in chat' });
		expect(toggle).toHaveAttribute('aria-checked', 'false');
		expect(screen.getByText(/Turn on the Debug button/)).toBeInTheDocument();

		await fireEvent.click(toggle);

		await waitFor(() => expect(toggle).toHaveAttribute('aria-checked', 'true'));
		expect(await seen[0].json()).toEqual({ enabled: true });
		expect(screen.getByText(/Press Debug under an answer/)).toBeInTheDocument();
	});

	it('says why the setting did not change', async () => {
		stubApi({ 'PUT /api/v1/admin/chat-debug': { status: 500, body: { detail: 'Disk full' } } });
		render(ChatDebugSettings, { enabled: true, snapshots: [], now });
		const toggle = screen.getByRole('switch', { name: 'Debug button in chat' });
		await fireEvent.click(toggle);
		await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Disk full'));
		expect(toggle).toHaveAttribute('aria-checked', 'true');
	});

	it('lists the snapshots, each linked to its page', () => {
		render(ChatDebugSettings, { enabled: true, snapshots, now });
		const rows = within(screen.getByRole('list', { name: 'Snapshots' })).getAllByRole('listitem');
		expect(rows.map((r) => r.getAttribute('aria-label'))).toEqual(['Old comedies', 'Heist films']);
		expect(rows[0]).toHaveTextContent('3 turns · saved 2 minutes ago');
		expect(rows[1]).toHaveTextContent('1 turn');
		expect(within(rows[0]).getByRole('link', { name: 'Old comedies' })).toHaveAttribute(
			'href',
			'/settings/debug/snapshots/s2'
		);
	});

	it('deletes one snapshot', async () => {
		const seen = stubApi({ 'DELETE /api/v1/admin/chat-debug/snapshots/s2': { status: 204 } });
		render(ChatDebugSettings, { enabled: true, snapshots, now });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete Old comedies' }));
		await waitFor(() =>
			expect(screen.queryByRole('listitem', { name: 'Old comedies' })).not.toBeInTheDocument()
		);
		expect(seen).toHaveLength(1);
		expect(screen.getByRole('listitem', { name: 'Heist films' })).toBeInTheDocument();
	});

	it('deletes every snapshot after asking once', async () => {
		const seen = stubApi({ 'DELETE /api/v1/admin/chat-debug/snapshots': { status: 204 } });
		render(ChatDebugSettings, { enabled: true, snapshots, now });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete all' }));
		const dialog = await screen.findByRole('dialog');
		expect(dialog).toHaveTextContent('This deletes all 2 of your debug snapshots.');
		expect(seen).toHaveLength(0);

		await fireEvent.click(within(dialog).getByRole('button', { name: 'Delete all' }));

		await waitFor(() => expect(screen.getByText('No snapshots yet')).toBeInTheDocument());
		expect(seen).toHaveLength(1);
		expect(toasts.map((t) => t.message)).toEqual(['Deleted every debug snapshot.']);
	});
});
