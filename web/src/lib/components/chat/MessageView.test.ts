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
const messages = [message('m1', 'user', 'Find heist movies'), message('m2', 'assistant', 'Here.')];

afterEach(() => vi.unstubAllGlobals());

describe('MessageView', () => {
	const search = {
		...message('search', 'assistant', ''),
		role: 'tool' as const,
		results: [
			{ id: 'i1', title: 'The Killing', year: 2011 },
			{ id: 'i2', title: 'Money Heist', year: 0 }
		]
	};

	it('links up to six distinct library matches from a saved answer, in search order', async () => {
		const onsuggest = vi.fn();
		render(MessageView, {
			messages: [
				messages[0],
				search,
				{
					...search,
					id: 'more',
					results: [
						search.results[0],
						...[3, 4, 5, 6, 7].map((n) => ({ id: 'i' + n, title: 'Show ' + n, year: 0 }))
					]
				},
				messages[1]
			],
			turn: null,
			library: 'TV',
			libraryId: 'l1',
			mediaType: 'show',
			onsuggest
		});

		const matches = within(screen.getByRole('list', { name: 'Shows found in TV' }));
		expect(matches.getAllByRole('link').map((link) => link.getAttribute('href'))).toEqual(
			[1, 2, 3, 4, 5, 6].map((n) => '/libraries/l1/items/i' + n)
		);
		expect(
			matches.getByRole('link', { name: 'The Killing (2011)' }).querySelector('img')
		).toHaveAttribute('src', '/api/v1/items/i1/poster?w=160');
		expect(matches.getByRole('link', { name: 'Money Heist' })).toBeVisible();
		expect(onsuggest).not.toHaveBeenCalled();
		await fireEvent.click(screen.getByRole('button', { name: 'Make a playlist' }));
		expect(onsuggest).toHaveBeenCalledWith('Draft a playlist from these shows.');
	});

	it('shows a draft once and offers to narrow it down only before staging', async () => {
		const onsuggest = vi.fn();
		const draft = {
			id: 'd1',
			messageId: 'm2',
			createdAt: messages[1].createdAt,
			draft: { title: 'Heist Night', target: 'playlist', items: ['i1', 'i2', 'i3', 'i4'] },
			items: [
				...search.results,
				{ id: 'i3', title: 'Rififi', year: 1955 },
				{ id: 'i4', title: 'Heat', year: 1995 }
			]
		};
		const props = {
			messages: [messages[0], search, messages[1]],
			turn: null,
			drafts: [draft],
			libraryId: 'l1',
			onsuggest
		};
		const view = render(MessageView, props);
		expect(screen.queryByRole('list', { name: /found in/ })).toBeNull();
		const questions = within(screen.getByRole('group', { name: 'Follow-up questions' }));
		await fireEvent.click(questions.getByRole('button', { name: 'Narrow it down' }));
		expect(onsuggest).toHaveBeenCalledWith(
			'Revise this draft to keep only the three strongest matches.'
		);
		await view.rerender({ ...props, drafts: [{ ...draft, proposalId: 'p1' }] });
		expect(screen.queryByRole('button', { name: 'Narrow it down' })).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Find similar movies' }));
		expect(onsuggest).toHaveBeenLastCalledWith('Find more movies like these in my library.');
	});

	it('offers only supported demo follow-ups and preserves a picked mention', async () => {
		const mention = '@[Alien](output:o1) add the prequels';
		const onsuggest = vi.fn();
		const view = render(MessageView, {
			messages,
			turn: null,
			demoPrompts: [messages[0].text, mention],
			onsuggest
		});
		const questions = within(screen.getByRole('group', { name: 'Follow-up questions' }));
		expect(questions.getByText('Ask in a new chat')).toBeVisible();
		expect(questions.getAllByRole('button')).toHaveLength(1);
		await fireEvent.click(questions.getByRole('button', { name: '@Alien add the prequels' }));
		expect(onsuggest).toHaveBeenCalledWith(mention);
		await view.rerender({ messages, turn: null, demoPrompts: [], onsuggest });
		expect(screen.queryByRole('group', { name: 'Follow-up questions' })).toBeNull();
	});

	it('keeps follow-ups off incomplete replies and queued messages', async () => {
		const props = { messages, turn: null, onsuggest: vi.fn() };
		const view = render(MessageView, props);
		const questions = () => screen.queryByRole('group', { name: 'Follow-up questions' });
		expect(questions()).toBeVisible();
		await view.rerender({
			...props,
			queued: [{ id: 1, conversationId: 'c1', text: 'More', sending: true }]
		});
		expect(questions()).toBeNull();
		await view.rerender({
			...props,
			queued: [],
			messages: [...messages, message('m3', 'user', 'More')]
		});
		expect(questions()).toBeNull();
		await view.rerender({
			...props,
			turn: { messageId: 'm1', text: 'Answering', tools: [], error: '', done: false }
		});
		expect(questions()).toBeNull();
	});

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
			'Looked through Movies for crime movies · 9 movies'
		);
		const steps = within(answer).getByRole('list', { name: 'Steps' });
		expect(
			within(steps)
				.getAllByRole('listitem')
				.map((li) => li.textContent)
		).toEqual([
			'Looked through Movies for crime movies · 9 movies',
			'Checked the details of 2 movies'
		]);
	});

	it('puts a turn’s drafts after its words, with Debug last', () => {
		render(MessageView, {
			turn: null,
			debug: true,
			messages: [
				messages[0],
				{
					...message('m2', 'assistant', ''),
					toolCalls: [{ id: 't1', name: 'draft_proposal', input: {} }]
				},
				{ ...message('m3', 'assistant', ''), role: 'tool' as const },
				message('m4', 'assistant', 'Rififi leads, for its silent break-in.')
			],
			drafts: [
				{
					id: 'd1',
					messageId: 'm2',
					createdAt: '2026-11-26T07:00:00Z',
					draft: { title: 'Heist Night', target: 'playlist', items: ['i1'] },
					items: [{ id: 'i1', title: 'Rififi', year: 1955 }]
				}
			]
		});
		const answer = screen.getByRole('listitem', { name: 'Mithrandir' });
		expect(
			[...answer.children].map(
				(el) => el.getAttribute('aria-label') ?? el.textContent?.trim().split('\n')[0]
			)
		).toEqual([
			'Drafted a list',
			'Rififi leads, for its silent break-in.',
			'Draft: Heist Night',
			'Debug'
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

	it('marks where a chat changed model with a quiet line', () => {
		const sent = (id: string, text: string, chatModel?: string) => ({
			...message(id, 'user', text),
			chatModel
		});
		render(MessageView, {
			messages: [
				sent('m1', 'Before models were kept'),
				message('m2', 'assistant', 'One.'),
				sent('m3', 'Silent comedies', 'Claude Sonnet'),
				message('m4', 'assistant', 'Two.'),
				sent('m5', 'More', 'Claude Sonnet'),
				message('m6', 'assistant', 'Three.'),
				sent('m7', 'Any with Harold Lloyd?', 'Qwen3 8B'),
				message('m8', 'assistant', 'Four.')
			],
			turn: null
		});

		const lines = screen.getAllByText(/^Switched to/);
		expect(lines.map((l) => l.textContent?.trim())).toEqual(['Switched to Qwen3 8B']);
		const items = screen.getAllByRole('listitem');
		const at = items.indexOf(lines[0].closest('li')!);
		expect(items[at + 1]).toHaveTextContent('Any with Harold Lloyd?');
	});

	it('marks the newest turn that gave up detail to make room', () => {
		render(MessageView, {
			messages: [
				message('m1', 'user', 'Christmas movies'),
				message('m2', 'assistant', 'Seven.'),
				message('m3', 'user', 'Which is shortest?'),
				message('m4', 'assistant', 'Elf.')
			],
			turn: null,
			trimmedThrough: 'm1',
			trimNote: 'Searches above now keep only their titles, to make room'
		});

		const line = screen.getByText('Searches above now keep only their titles, to make room');
		const items = screen.getAllByRole('listitem');
		const at = items.indexOf(line.closest('li')!);
		expect(items[at - 1]).toHaveTextContent('Seven.');
		expect(items[at + 1]).toHaveTextContent('Which is shortest?');
	});
});
