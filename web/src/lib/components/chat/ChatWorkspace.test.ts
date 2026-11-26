import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FakeEventSource } from '$lib/testing/eventsource';
import { stubApi, type Reply } from '$lib/testing/fetch';
import ChatWorkspace from './ChatWorkspace.svelte';

const at = '2026-11-26T07:00:00Z';
const conv = (id: string, title = '') => ({
	id,
	libraryId: 'l1',
	title,
	createdAt: at,
	updatedAt: at
});
const msg = (id: string, role: string, text: string, toolCalls: unknown[] | null = null) => ({
	id,
	role,
	text,
	toolCalls,
	toolResults: null,
	inputTokens: 0,
	outputTokens: 0,
	createdAt: at
});
const detail = (id: string, messages: unknown[]) => ({
	status: 200,
	body: { ...conv(id, 'Heists'), messages, drafts: [] }
});
const ready = {
	status: 200,
	body: { state: 'ready', itemsEmbedded: 9, itemsTotal: 9, readyAt: at }
};
const list = (...cs: unknown[]) => ({
	status: 200,
	body: { conversations: cs, offset: 0, limit: 50 }
});

function routes(extra: Record<string, Reply | Reply[] | ((r: Request) => Reply)> = {}) {
	return stubApi({
		'GET /api/v1/libraries/l1/conversations': list(conv('c1', 'Heists')),
		'GET /api/v1/libraries/l1/index': ready,
		...extra
	});
}

// The page loads once the stream says it is subscribed.
async function start() {
	render(ChatWorkspace, { libraryId: 'l1' });
	FakeEventSource.last!.send('ready', {});
	return FakeEventSource.last!;
}

const chat = (kind: string, rest: Record<string, string> = {}) => ({
	conversationId: 'c1',
	messageId: 'm1',
	kind,
	...rest
});

beforeEach(() => vi.stubGlobal('EventSource', FakeEventSource));
afterEach(() => vi.unstubAllGlobals());

describe('ChatWorkspace', () => {
	it('opens a conversation with its messages and compact tool lines', async () => {
		routes({
			'GET /api/v1/conversations/c1': detail('c1', [
				msg('m1', 'user', 'Find heist films'),
				msg('m2', 'assistant', '', [{ id: 't1', name: 'search_library', input: {} }]),
				msg('m3', 'tool', 'raw result'),
				msg('m4', 'assistant', 'Here are three.')
			])
		});
		await start();
		await fireEvent.click(await screen.findByRole('button', { name: 'Heists' }));
		const view = await screen.findByRole('list', { name: 'Messages' });
		expect(within(view).getByText('Find heist films')).toBeInTheDocument();
		expect(within(view).getByText('search_library')).toBeInTheDocument();
		expect(within(view).getByText('Here are three.')).toBeInTheDocument();
		expect(within(view).queryByText('raw result')).not.toBeInTheDocument();
	});

	it('starts a conversation, streams the reply and reloads when it finishes', async () => {
		const seen = routes({
			'GET /api/v1/libraries/l1/conversations': list(),
			'POST /api/v1/libraries/l1/conversations': { status: 201, body: conv('c1') },
			'POST /api/v1/conversations/c1/messages': {
				status: 202,
				body: {
					message: msg('m1', 'user', 'Something cosy'),
					job: {
						id: 'j1',
						type: 'chat.turn',
						status: 'queued',
						attempts: 0,
						progressDone: 0,
						progressTotal: 0
					}
				}
			},
			'GET /api/v1/conversations/c1': detail('c1', [
				msg('m1', 'user', 'Something cosy'),
				msg('m2', 'assistant', 'Try Paddington.')
			])
		});
		const stream = await start();
		await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), {
			target: { value: 'Something cosy' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(await screen.findByText('Something cosy')).toBeInTheDocument();
		expect(screen.getByText('Thinking…')).toBeInTheDocument();

		stream.send('chat', chat('tool_started', { tool: 'search_library', summary: '“cosy”' }));
		stream.send('chat', chat('tool_finished', { tool: 'search_library', summary: '12 films' }));
		stream.send('chat', chat('token', { text: 'Try ' }));
		stream.send('chat', chat('token', { text: 'Padd' }));
		const live = await screen.findByRole('listitem', { name: 'Reply in progress' });
		await waitFor(() => expect(live).toHaveTextContent('Try Padd'));
		expect(live).toHaveTextContent('search_library: 12 films');

		stream.send('chat', chat('title', { title: 'Cosy films' }));
		expect(await screen.findByRole('button', { name: 'Cosy films' })).toBeInTheDocument();

		stream.send('chat', chat('finished'));
		expect(await screen.findByText('Try Paddington.')).toBeInTheDocument();
		expect(screen.queryByRole('listitem', { name: 'Reply in progress' })).not.toBeInTheDocument();
		expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue('');
		const sent = seen.find((r) => r.url.endsWith('/conversations/c1/messages'))!;
		expect(await sent.json()).toEqual({ text: 'Something cosy' });
	});

	it('says when a reply fails', async () => {
		routes({ 'GET /api/v1/conversations/c1': detail('c1', [msg('m1', 'user', 'Hi')]) });
		const stream = await start();
		await fireEvent.click(await screen.findByRole('button', { name: 'Heists' }));
		await screen.findByText('Hi');
		stream.send('chat', chat('failed', { error: 'model timed out' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('The reply failed: model timed out');
	});

	it('keeps the message when another reply is still running', async () => {
		routes({
			'GET /api/v1/conversations/c1': detail('c1', []),
			'POST /api/v1/conversations/c1/messages': {
				status: 409,
				body: { status: 409, detail: 'a chat reply is already running; wait for it to finish' }
			}
		});
		await start();
		await fireEvent.click(await screen.findByRole('button', { name: 'Heists' }));
		const box = screen.getByRole('textbox', { name: 'Message' });
		await fireEvent.input(box, { target: { value: 'And comedies?' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'a chat reply is already running; wait for it to finish'
		);
		expect(box).toHaveValue('And comedies?');
	});

	it('says when search by meaning is unavailable and links to the index', async () => {
		routes({
			'GET /api/v1/libraries/l1/index': {
				status: 200,
				body: { state: 'building', itemsEmbedded: 0, itemsTotal: 9 }
			}
		});
		await start();
		const note = await screen.findByRole('note');
		expect(note).toHaveTextContent('search by meaning is unavailable');
		expect(within(note).getByRole('link', { name: 'See the index state' })).toHaveAttribute(
			'href',
			'/libraries/l1'
		);
	});

	it('reloads the conversation after the stream reconnects', async () => {
		routes({
			'GET /api/v1/conversations/c1': [
				detail('c1', [msg('m1', 'user', 'Hi')]),
				detail('c1', [msg('m1', 'user', 'Hi'), msg('m2', 'assistant', 'Hello there.')])
			]
		});
		const stream = await start();
		await fireEvent.click(await screen.findByRole('button', { name: 'Heists' }));
		await screen.findByText('Hi');
		stream.send('chat', chat('token', { text: 'Hel' }));
		await screen.findByText('Hel');
		stream.send('ready', {});
		expect(await screen.findByText('Hello there.')).toBeInTheDocument();
		expect(screen.queryByText('Hel')).not.toBeInTheDocument();
	});

	it('shows a draft after the message that made it and keeps it staged after reload', async () => {
		const withDraft = (proposalId?: string) => ({
			status: 200,
			body: {
				...conv('c1', 'Heists'),
				messages: [
					msg('m1', 'user', 'Make a heist collection'),
					msg('m2', 'assistant', '', [{ id: 't1', name: 'draft_proposal', input: {} }]),
					msg('m3', 'tool', 'raw result'),
					msg('m4', 'assistant', 'Drafted it.')
				],
				drafts: [
					{
						id: 'd1',
						messageId: 'm2',
						createdAt: at,
						draft: { title: 'Heist Night', type: 'genre', target: 'collection', items: ['i1'] },
						items: [{ id: 'i1', title: 'Rififi', year: 1955 }],
						proposalId
					}
				]
			}
		});
		routes({
			'GET /api/v1/conversations/c1': [withDraft(), withDraft('p9')],
			'POST /api/v1/chat-drafts/d1/stage': { status: 201, body: { id: 'p9' } }
		});
		const stream = await start();
		await fireEvent.click(await screen.findByRole('button', { name: 'Heists' }));
		const card = await screen.findByRole('article', { name: 'Draft: Heist Night' });
		const before = (a: Node, b: Node) =>
			Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
		expect(before(screen.getByText('draft_proposal'), card)).toBe(true);
		expect(before(card, screen.getByText('Drafted it.'))).toBe(true);

		await fireEvent.click(within(card).getByRole('button', { name: 'Stage' }));
		expect(
			await within(card).findByRole('link', { name: 'Open in the review queue' })
		).toHaveAttribute('href', '/proposals/p9');

		stream.send('ready', {});
		const again = await screen.findByRole('article', { name: 'Draft: Heist Night' });
		expect(within(again).getByText('Staged')).toBeInTheDocument();
		expect(within(again).queryByRole('button', { name: 'Stage' })).not.toBeInTheDocument();
	});

	it('deletes a conversation after confirming', async () => {
		const seen = routes({ 'DELETE /api/v1/conversations/c1': { status: 204 } });
		await start();
		await fireEvent.click(await screen.findByRole('button', { name: 'Delete Heists' }));
		const dialog = await screen.findByRole('dialog');
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));
		await waitFor(() =>
			expect(screen.queryByRole('button', { name: 'Heists' })).not.toBeInTheDocument()
		);
		expect(seen.some((r) => r.method === 'DELETE')).toBe(true);
	});
});
