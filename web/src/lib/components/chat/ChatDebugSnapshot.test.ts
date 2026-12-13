import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import { toasts } from '../ui/toast.svelte';
import ChatDebugSnapshot from './ChatDebugSnapshot.svelte';

const goto = vi.hoisted(() => vi.fn());
vi.mock('$app/navigation', () => ({ goto }));

const debug = (system: string, reply: string) => ({
	system,
	tools: ['filter_library'],
	messages: [{ role: 'user' as const, text: 'Comedies?', toolCalls: [], toolResults: [] }],
	rounds: [
		{
			reply: { role: 'assistant' as const, text: reply, toolCalls: [], toolResults: [] },
			results: [],
			inputTokens: 100,
			outputTokens: 5,
			cacheReadTokens: 0,
			cacheWriteTokens: 0
		}
	]
});
const snapshot = {
	id: 's1',
	conversationId: 'c1',
	messageId: 'm3',
	title: 'Old comedies',
	turnCount: 3,
	createdAt: '2026-12-13T03:58:00Z',
	model: 'anthropic claude-sonnet-5-5',
	text: 'Mithrandir chat debug snapshot\nChat: Old comedies\n',
	turns: [
		{ messageId: 'm1', asked: 'Hello' },
		{ messageId: 'm2', asked: 'Comedies?', debug: debug('first system', 'Here.') },
		{ messageId: 'm3', asked: 'Older ones?', debug: debug('last system', 'None, sorry.') }
	]
};
const now = () => new Date('2026-12-13T04:00:00Z');

beforeEach(() => {
	toasts.length = 0;
	goto.mockReset();
});
afterEach(() => vi.unstubAllGlobals());

describe('ChatDebugSnapshot', () => {
	it('shows every turn, the last in full and earlier ones folded', () => {
		render(ChatDebugSnapshot, { snapshot, now });

		expect(screen.getByRole('heading', { name: 'Old comedies' })).toBeInTheDocument();
		expect(
			screen
				.getByText(/3 turns · saved/)
				.textContent?.replace(/\s+/g, ' ')
				.trim()
		).toBe('3 turns · saved 2 minutes ago · anthropic claude-sonnet-5-5');
		const turns = within(screen.getByRole('list', { name: 'Turns' }));
		expect(turns.getByRole('listitem', { name: 'Turn 1' })).toHaveTextContent('Not kept');
		const second = turns.getByRole('listitem', { name: 'Turn 2' });
		expect(within(second).getByText('first system').closest('details')).not.toBeNull();
		const third = turns.getByRole('listitem', { name: 'Turn 3' });
		expect(third).toHaveTextContent('Turn 3 of 3 · Older ones?');
		expect(within(third).getByText('last system').closest('details')).toBeNull();
	});

	it('copies the whole snapshot as text', async () => {
		const writeText = vi.fn(async () => {});
		vi.stubGlobal('navigator', { clipboard: { writeText } });
		render(ChatDebugSnapshot, { snapshot, now });

		await fireEvent.click(screen.getByRole('button', { name: 'Copy all as text' }));

		await waitFor(() => expect(screen.getByRole('button', { name: 'Copied' })).toBeInTheDocument());
		expect(writeText).toHaveBeenCalledWith(snapshot.text);
	});

	it('shows the text to copy by hand when the browser will not copy', async () => {
		vi.stubGlobal('navigator', {
			clipboard: { writeText: vi.fn(async () => Promise.reject(new Error('insecure'))) }
		});
		document.execCommand = vi.fn(() => false);
		render(ChatDebugSnapshot, { snapshot, now });

		await fireEvent.click(screen.getByRole('button', { name: 'Copy all as text' }));

		const area = await screen.findByRole('textbox', { name: 'Snapshot as text' });
		expect(area).toHaveValue(snapshot.text);
	});

	it('deletes the snapshot and goes back to Debug', async () => {
		stubApi({ 'DELETE /api/v1/admin/chat-debug/snapshots/s1': { status: 204 } });
		render(ChatDebugSnapshot, { snapshot, now });

		await fireEvent.click(screen.getByRole('button', { name: 'Delete' }));

		await waitFor(() => expect(goto).toHaveBeenCalledWith('/settings/debug'));
		expect(toasts.map((t) => t.message)).toEqual(['Deleted the snapshot of “Old comedies”.']);
	});
});
