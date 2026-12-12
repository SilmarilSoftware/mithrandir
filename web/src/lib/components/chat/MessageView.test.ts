import { render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
import { setSession } from '#lib/session.svelte.ts';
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

afterEach(() => setSession(null));

describe('MessageView', () => {
	it('links each of an admin’s turns to its prompt debug page from the answer', () => {
		setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok');
		render(MessageView, { messages, turn: null });

		const links = screen.getAllByRole('link', { name: 'Debug this turn' });
		expect(links).toHaveLength(1);
		expect(links[0]).toHaveAttribute('href', '/settings/debug/turns/m1');
		expect(within(screen.getByRole('listitem', { name: 'Mithrandir' })).getByRole('link')).toBe(
			links[0]
		);
		expect(
			within(screen.getByRole('listitem', { name: 'You' })).queryByRole('link')
		).not.toBeInTheDocument();
	});

	it('keeps the debug link off a turn that is still running', () => {
		setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok');
		const turn = { messageId: 'm1', text: '', tools: [], error: '', done: false };
		render(MessageView, { messages: messages.slice(0, 1), turn });

		expect(screen.queryByRole('link', { name: 'Debug this turn' })).not.toBeInTheDocument();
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

	it('shows no debug link to a member', () => {
		setSession({ id: 'u2', username: 'sam', displayName: '', role: 'member' }, 'tok');
		render(MessageView, { messages, turn: null });

		expect(screen.queryByRole('link', { name: 'Debug' })).not.toBeInTheDocument();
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
