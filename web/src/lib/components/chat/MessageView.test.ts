import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import MessageView from './MessageView.svelte';

const message = (id: string, role: 'user' | 'assistant', text: string) => ({
	id,
	role,
	text,
	toolCalls: null,
	toolResults: null,
	inputTokens: 0,
	outputTokens: 0,
	createdAt: '2026-11-26T07:00:00Z'
});
const messages = [message('m1', 'user', 'Find heist films'), message('m2', 'assistant', 'Here.')];

afterEach(() => vi.unstubAllGlobals());

describe('MessageView', () => {
	it('offers Debug on each finished turn and saves a snapshot of the chat', async () => {
		const seen = stubApi({
			'POST /api/v1/admin/chat-debug/snapshots': {
				status: 201,
				body: { id: 's1', conversationId: 'c1', messageId: 'm1', title: 'Heist', turnCount: 1 }
			}
		});
		render(MessageView, { messages, turn: null, debug: true });

		const answer = within(screen.getByRole('listitem', { name: 'Mithrandir' }));
		expect(
			within(screen.getByRole('listitem', { name: 'You' })).queryByRole('button', { name: 'Debug' })
		).not.toBeInTheDocument();
		await fireEvent.click(answer.getByRole('button', { name: 'Debug' }));

		await waitFor(() => expect(answer.getByRole('link', { name: 'Open it' })).toBeInTheDocument());
		expect(answer.getByRole('link', { name: 'Open it' })).toHaveAttribute(
			'href',
			'/settings/debug/snapshots/s1'
		);
		expect(answer.getByRole('status')).toHaveTextContent('Debug snapshot saved.');
		expect(await seen[0].json()).toEqual({ messageId: 'm1' });
	});

	it('says why a snapshot could not be saved', async () => {
		stubApi({
			'POST /api/v1/admin/chat-debug/snapshots': {
				status: 409,
				body: { detail: 'this turn’s debug is no longer kept' }
			}
		});
		render(MessageView, { messages, turn: null, debug: true });
		await fireEvent.click(screen.getByRole('button', { name: 'Debug' }));
		await waitFor(() =>
			expect(screen.getByRole('alert')).toHaveTextContent('this turn’s debug is no longer kept')
		);
	});

	it('keeps Debug off a turn that is still running', () => {
		const turn = { messageId: 'm1', text: '', tools: [], error: '', done: false };
		render(MessageView, { messages: messages.slice(0, 1), turn, debug: true });

		expect(screen.queryByRole('button', { name: 'Debug' })).not.toBeInTheDocument();
		expect(screen.getByRole('listitem', { name: 'Reply in progress' })).toHaveTextContent(
			'Thinking…'
		);
	});

	it('folds a turn of several calls into one line that opens to each call', () => {
		const call = (id: string, name: string, input: unknown) => ({ id, name, input });
		render(MessageView, {
			library: 'Movies',
			turn: null,
			messages: [
				messages[0],
				{
					...message('m2', 'assistant', ''),
					toolCalls: [
						call('t1', 'filter_library', { genre: 'Crime' }),
						call('t2', 'inspect_items', { items: [1, 2] })
					]
				},
				{
					...message('m3', 'assistant', ''),
					role: 'tool' as const,
					toolResults: [{ callId: 't1', name: 'filter_library', output: { total: 9, cards: '' } }]
				},
				message('m4', 'assistant', 'Here.')
			]
		});
		const answer = screen.getByRole('listitem', { name: 'Mithrandir' });
		expect(answer.querySelector('summary')).toHaveTextContent(
			'Looked through Movies for crime films · 9 films'
		);
		const steps = within(answer).getByRole('list', { name: 'Steps' });
		expect(
			within(steps)
				.getAllByRole('listitem')
				.map((li) => li.textContent)
		).toEqual([
			'Looked through Movies for crime films · 9 films',
			'Checked the details of 2 films'
		]);
	});

	it('shows no Debug button unless Debug is on', () => {
		render(MessageView, { messages, turn: null });

		expect(screen.queryByRole('button', { name: 'Debug' })).not.toBeInTheDocument();
	});

	it('renders Markdown in replies, saved and streaming, and keeps the user’s words plain', () => {
		const saved = [
			message('m1', 'user', 'Pick **two**'),
			message('m2', 'assistant', '- **Ponyo**: playful\n- Totoro'),
			message('m3', 'user', 'More')
		];
		const turn = {
			messageId: 'm3',
			text: 'Also **Kiki** and **Por',
			tools: [],
			error: '',
			done: false
		};
		render(MessageView, { messages: saved, turn });

		const you = screen.getAllByRole('listitem', { name: 'You' })[0];
		expect(you).toHaveTextContent('Pick **two**');
		expect(you.querySelector('strong')).toBeNull();

		const answer = screen.getByRole('listitem', { name: 'Mithrandir' });
		expect(answer.querySelector('ul li strong')).toHaveTextContent('Ponyo');

		const live = screen.getByRole('listitem', { name: 'Reply in progress' });
		expect(live).toHaveTextContent('Also Kiki and **Por');
		expect(live.querySelectorAll('strong')).toHaveLength(1);
	});
});
