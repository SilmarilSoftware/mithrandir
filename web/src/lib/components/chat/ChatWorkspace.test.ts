import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi, type Reply } from '#lib/testing/fetch.ts';
import { demoChatRefusal, demoRefusal } from '#lib/demo.svelte.ts';
import { setSession } from '#lib/session.svelte.ts';
import ChatWorkspace from './ChatWorkspace.svelte';
import { dropdownOptions, openDropdown, pickOption } from '#lib/testing/dropdown.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn(), afterNavigate: vi.fn() }));

const at = '2026-11-26T07:00:00Z';
// Local times, so Today and Earlier split the same in every time zone.
const now = () => new Date(2026, 10, 26, 15, 0);
const conv = (id: string, title = '', libraryId = 'l1', updatedAt = at) => ({
	id,
	libraryId,
	libraryTitle: libraryId === 'l1' ? 'Movies' : 'Anime',
	title,
	createdAt: updatedAt,
	updatedAt
});
const library = (id: string, title: string, itemCount: number, enabled = true) => ({
	id,
	connectionId: 'conn1',
	serverName: 'Home',
	title,
	mediaType: 'movie',
	enabled,
	itemCount,
	syncedAt: at,
	syncState: 'synced' as const
});
const libraries = [library('l1', 'Movies', 21), library('l2', 'Anime', 9)];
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

function routes(
	extra: Record<string, Reply | Reply[] | ((r: Request) => Reply | Promise<Reply>)> = {}
) {
	return stubApi({
		'GET /api/v1/conversations': list(conv('c1', 'Heists')),
		'GET /api/v1/libraries/l1/index': ready,
		'GET /api/v1/libraries/l2/index': ready,
		'GET /api/v1/libraries/l1/items': { status: 200, body: { items: [] } },
		'GET /api/v1/libraries/l2/items': { status: 200, body: { items: [] } },
		'GET /api/v1/libraries/l1/outputs': { status: 200, body: { outputs: [] } },
		'GET /api/v1/libraries/l2/outputs': { status: 200, body: { outputs: [] } },
		...extra
	});
}

// The page loads once the stream says it is subscribed. conversationId is
// the one the URL opens, '' for a new chat.
async function start(conversationId = '', wanted = '') {
	const view = render(ChatWorkspace, { conversationId, libraries, wanted, now });
	FakeEventSource.last!.send('ready', {});
	return { stream: FakeEventSource.last!, view };
}

const chat = (kind: string, rest: Record<string, string> = {}) => ({
	conversationId: 'c1',
	messageId: 'm1',
	kind,
	...rest
});

beforeEach(() => {
	vi.stubGlobal('EventSource', FakeEventSource);
	localStorage.clear();
});
afterEach(() => vi.unstubAllGlobals());

describe('ChatWorkspace', () => {
	it('keeps a prefilled new chat ready to edit in the chosen library', () => {
		routes();
		render(ChatWorkspace, {
			conversationId: '',
			wanted: 'l2',
			prompt: 'Make a playlist',
			libraries
		});
		expect(screen.getByRole('heading', { name: 'What would you like to watch?' })).toBeVisible();
		expect(screen.getByRole('combobox', { name: 'Chat about' })).toHaveAccessibleDescription(
			'9 movies'
		);
		const message = screen.getByRole('textbox', { name: 'Message' });
		expect(message).toHaveFocus();
		expect(message).toHaveValue('Make a playlist');
	});

	it('leaves out the history controls until there is a conversation to reopen', async () => {
		routes({ 'GET /api/v1/conversations': list() });
		await start();
		expect(screen.queryByRole('navigation', { name: 'Conversations' })).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Conversations' })).not.toBeInTheDocument();
		expect(screen.getByRole('textbox', { name: 'Message' })).toBeVisible();
	});

	it('offers three editable suggestions in a new chat without creating a conversation', async () => {
		const seen = routes();
		await start();
		const suggestions = screen.getByRole('group', { name: 'Suggestions' });
		expect(within(suggestions).getAllByRole('button')).toHaveLength(3);
		const idea = within(suggestions).getByRole('button', {
			name: 'Find something to watch A thriller for tonight'
		});
		await fireEvent.click(idea);
		const message = screen.getByRole('textbox', { name: 'Message' });
		expect(message).toHaveValue('A thriller for tonight');
		expect(message).toHaveFocus();
		await fireEvent.input(message, {
			target: { value: 'A thriller for tonight under 90 minutes' }
		});
		expect(suggestions).toBeInTheDocument();
		expect(seen.some((r) => r.method === 'POST')).toBe(false);
	});

	it('matches each starting point to the selected library and server permissions', async () => {
		const seen = routes();
		const shows = { ...libraries[1], connectionId: 'shared', mediaType: 'show' };
		render(ChatWorkspace, {
			conversationId: '',
			libraries: [libraries[0], shows],
			ownedConnections: ['conn1']
		});
		const message = screen.getByRole('textbox', { name: 'Message' });
		const choose = (name: RegExp) => fireEvent.click(screen.getByRole('button', { name }));
		await choose(/^Build a collection/);
		expect(message).toHaveValue('Make a collection of space documentaries');
		await choose(/^Organize my library/);
		expect(message).toHaveValue('Which movies are missing from a collection?');
		await pickOption(screen.getByRole('combobox', { name: 'Chat about' }), 'Anime');
		expect(message).toHaveValue('');
		expect(screen.queryByRole('button', { name: /Build a collection/ })).toBeNull();
		await choose(/^Build a playlist/);
		expect(message).toHaveValue('Make a playlist of crime dramas');
		await choose(/^Find something to watch/);
		expect(message).toHaveValue('A show for tonight');
		await fireEvent.input(message, { target: { value: 'I want something short' } });
		await pickOption(screen.getByRole('combobox', { name: 'Chat about' }), 'Movies');
		expect(message).toHaveValue('I want something short');
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(0);
	});

	it('preserves the picked collection ID when editing an inspiration prompt', async () => {
		const seen = routes({
			'GET /api/v1/libraries/l1/outputs': {
				status: 200,
				body: {
					outputs: [
						{
							id: 'o1',
							libraryId: 'l1',
							title: 'Heists',
							kind: 'collection',
							posters: [{ id: 'a', title: 'Rififi' }],
							itemCount: 1
						}
					]
				}
			},
			'POST /api/v1/libraries/l1/conversations': { status: 201, body: conv('c2') },
			'POST /api/v1/conversations/c2/messages': { status: 500 }
		});
		await start();
		await fireEvent.click(await screen.findByRole('button', { name: 'Explore Heists' }));
		const message = screen.getByRole('textbox', { name: 'Message' });
		expect(message).toHaveFocus();
		expect(message).toHaveValue('Which movies would fit in @Heists?');
		await fireEvent.input(message, {
			target: { value: 'Which movies would fit in @Heists? Only comedies.' }
		});
		await fireEvent.keyDown(message, { key: 'Enter' });
		await waitFor(() => expect(seen.filter((r) => r.method === 'POST')).toHaveLength(2));
		const sent = seen.find((r) => r.url.endsWith('/c2/messages'))!;
		expect(await sent.json()).toEqual({
			text: 'Which movies would fit in @[Heists](output:o1)? Only comedies.'
		});
	});

	it('leaves a selected collection behind when opening another library’s conversation', async () => {
		const elsewhere = conv('c2', 'Ghibli', 'l2');
		routes({
			'GET /api/v1/conversations': list(elsewhere),
			'GET /api/v1/conversations/c2': {
				status: 200,
				body: { ...elsewhere, messages: [], drafts: [] }
			},
			'GET /api/v1/libraries/l1/outputs': {
				status: 200,
				body: {
					outputs: [
						{
							id: 'o1',
							libraryId: 'l1',
							title: 'Heists',
							kind: 'collection',
							posters: [{ id: 'a', title: 'Rififi' }],
							itemCount: 1
						}
					]
				}
			}
		});
		const { view } = await start();
		await fireEvent.click(await screen.findByRole('button', { name: 'Explore Heists' }));
		const message = screen.getByRole('textbox', { name: 'Message' });
		expect(message).toHaveValue('Which movies would fit in @Heists?');
		await view.rerender({ conversationId: 'c2' });
		await screen.findByRole('heading', { name: 'Ghibli' });
		expect(message).toHaveValue('');
	});

	it('opens mentions from the composer without losing an existing question', async () => {
		const seen = routes();
		await start();
		const message = screen.getByRole('textbox', { name: 'Message' });
		await fireEvent.input(message, { target: { value: 'More for' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Mention a collection or playlist' }));
		expect(message).toHaveValue('More for @');
		expect(message).toHaveFocus();
		expect(
			await screen.findByText('Movies has no collections or playlists from Mithrandir yet.')
		).toBeVisible();
		expect(seen.some((r) => r.method === 'POST')).toBe(false);
	});

	it("offers the public demo's questions, sending a mention as picked", async () => {
		const prompts = [
			'Find me some Christmas movies',
			'@[Alien Anthology](output:o1) add the prequels and Romulus'
		];
		setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok', {
			resetsAt: at,
			prompts
		});
		const seen = routes({
			'GET /api/v1/conversations': list(),
			'POST /api/v1/libraries/l1/conversations': {
				status: 201,
				body: { id: 'c1', libraryId: 'l1', title: '', createdAt: at, updatedAt: at }
			},
			'POST /api/v1/conversations/c1/messages': { status: 500 }
		});
		try {
			await start();
			const suggestions = screen.getByRole('group', { name: 'Suggestions' });
			const buttons = within(suggestions).getAllByRole('button');
			expect(buttons).toHaveLength(2);
			expect(buttons[0]).toHaveAccessibleName(
				'Find something to watch Find me some Christmas movies'
			);
			expect(buttons[1]).toHaveAccessibleName(
				'Expand a collection @Alien Anthology add the prequels and Romulus'
			);
			await fireEvent.click(buttons[1]);
			expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue(
				'@Alien Anthology add the prequels and Romulus'
			);
			await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
			await waitFor(() =>
				expect(seen.some((r) => r.url.endsWith('/conversations/c1/messages'))).toBe(true)
			);
			const sent = seen.find((r) => r.url.endsWith('/conversations/c1/messages'))!;
			expect(await sent.json()).toMatchObject({ text: prompts[1] });
		} finally {
			setSession(null);
		}
	});

	it('opens a fresh chat for a scripted demo follow-up and leaves it unsent', async () => {
		const prompts = ['Find me some Christmas movies', 'Make me a playlist for movie night'];
		setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok', {
			resetsAt: at,
			prompts
		});
		const seen = routes({
			'GET /api/v1/conversations/c1': detail('c1', [
				msg('m1', 'user', prompts[0]),
				msg('m2', 'assistant', 'Try Elf.')
			])
		});
		try {
			await start('c1');
			const next = await screen.findByRole('group', { name: 'Follow-up questions' });
			await fireEvent.click(within(next).getByRole('button', { name: prompts[1] }));
			expect(goto).toHaveBeenCalledWith('/chat', { reset: false });
			expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue(prompts[1]);
			expect(seen.some((r) => r.method === 'POST')).toBe(false);
		} finally {
			setSession(null);
		}
	});

	it('refuses any other question on the public demo before starting a chat', async () => {
		setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok', {
			resetsAt: at,
			prompts: ['Find me some Christmas movies']
		});
		const seen = routes({ 'GET /api/v1/conversations': list() });
		try {
			await start();
			const message = screen.getByRole('textbox', { name: 'Message' });
			await fireEvent.input(message, { target: { value: 'The best heist movie' } });
			await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
			expect(demoRefusal).toEqual({
				open: true,
				message: "The demo's chat answers only the suggested questions."
			});
			expect(message).toHaveValue('The best heist movie');
			expect(seen.some((r) => r.method === 'POST')).toBe(false);
		} finally {
			setSession(null);
			demoRefusal.open = false;
		}
	});

	it('refuses any other question in an open chat on the public demo without sending it', async () => {
		setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok', {
			resetsAt: at,
			prompts: ['Find me some Christmas movies']
		});
		const seen = routes({ 'GET /api/v1/conversations/c1': detail('c1', []) });
		try {
			await start('c1');
			await screen.findByRole('heading', { name: 'Heists' });
			const message = screen.getByRole('textbox', { name: 'Message' });
			await fireEvent.input(message, { target: { value: 'The best heist movie' } });
			await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
			expect(demoRefusal.open).toBe(true);
			expect(message).toHaveValue('The best heist movie');
			expect(seen.some((r) => r.method === 'POST')).toBe(false);
		} finally {
			setSession(null);
			demoRefusal.open = false;
		}
	});

	it('sends the public demo its questions one at a time', async () => {
		const prompts = ['Find me some Christmas movies', 'Space documentaries'];
		setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok', {
			resetsAt: at,
			prompts
		});
		const seen = routes({
			'GET /api/v1/conversations/c1': detail('c1', []),
			'POST /api/v1/conversations/c1/messages': [
				{
					status: 409,
					body: { status: 409, detail: 'busy', errors: [{ location: 'job', value: 'j9' }] }
				},
				{
					status: 202,
					body: {
						message: msg('m1', 'user', prompts[0]),
						job: {
							id: 'j10',
							type: 'chat.turn',
							status: 'queued',
							attempts: 0,
							progressDone: 0,
							progressTotal: 0
						}
					}
				}
			]
		});
		try {
			const { stream } = await start('c1');
			await screen.findByRole('heading', { name: 'Heists' });
			for (const p of prompts) {
				await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), {
					target: { value: p }
				});
				await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
			}
			await waitFor(() =>
				expect(screen.getAllByRole('listitem', { name: 'Not sent yet' })).toHaveLength(2)
			);
			stream.send('job', {
				id: 'j9',
				type: 'chat.turn',
				status: 'succeeded',
				attempts: 1,
				progressDone: 0,
				progressTotal: 0
			});
			await waitFor(() => expect(seen.filter((r) => r.method === 'POST')).toHaveLength(2));
			const last = seen.filter((r) => r.method === 'POST').at(-1)!;
			expect(await last.clone().json()).toEqual({ text: prompts[0] });
			expect(screen.getByRole('listitem', { name: 'Not sent yet' })).toHaveTextContent(prompts[1]);
		} finally {
			setSession(null);
			demoRefusal.open = false;
		}
	});

	it('sends a message the public demo refuses only once', async () => {
		setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok', {
			resetsAt: at,
			prompts: ['Find me some Christmas movies']
		});
		const seen = routes({
			'GET /api/v1/conversations/c1': detail('c1', []),
			'POST /api/v1/conversations/c1/messages': {
				status: 403,
				body: { status: 403, detail: demoChatRefusal }
			}
		});
		try {
			await start('c1');
			await screen.findByRole('heading', { name: 'Heists' });
			await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), {
				target: { value: 'Find me some Christmas movies' }
			});
			await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
			const refused = await screen.findByRole('listitem', { name: 'Not sent yet' });
			await waitFor(() =>
				expect(within(refused).getByRole('alert')).toHaveTextContent(/^Not sent$/)
			);
			expect(demoRefusal.open).toBe(true);
			expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1);
		} finally {
			setSession(null);
			demoRefusal.open = false;
		}
	});

	it('opens a conversation with its messages and one quiet line for the tool calls', async () => {
		routes({
			'GET /api/v1/conversations/c1': detail('c1', [
				msg('m1', 'user', 'Find heist movies'),
				msg('m2', 'assistant', '', [
					{ id: 't1', name: 'search_library', input: { query: 'heist' } }
				]),
				{
					...msg('m3', 'tool', 'raw result'),
					toolResults: [
						{ callId: 't1', name: 'search_library', output: { cards: '1 | A\n2 | B\n3 | C' } }
					]
				},
				msg('m4', 'assistant', 'Here are three.')
			])
		});
		await start('c1');
		const view = await screen.findByRole('list', { name: 'Messages' });
		expect(within(view).getByRole('listitem', { name: 'You' })).toHaveTextContent(
			'Find heist movies'
		);
		const answer = within(view).getByRole('listitem', { name: 'Mithrandir' });
		expect(answer).toHaveTextContent('Searched Movies for “heist” · 3 movies');
		expect(answer).toHaveTextContent('Here are three.');
		expect(view).not.toHaveTextContent('search_library');
		expect(within(view).queryByText('raw result')).not.toBeInTheDocument();
	});

	it('starts a conversation, streams the reply and reloads when it finishes', async () => {
		const seen = routes({
			'GET /api/v1/conversations': list(),
			'POST /api/v1/libraries/l1/conversations': {
				status: 201,
				body: { id: 'c1', libraryId: 'l1', title: '', createdAt: at, updatedAt: at }
			},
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
		const { stream } = await start();
		const welcome = screen.getByRole('heading', { name: 'What would you like to watch?' });
		await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), {
			target: { value: 'Something cosy' }
		});
		expect(welcome).toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(await screen.findByText('Something cosy')).toBeInTheDocument();
		expect(welcome).not.toBeInTheDocument();
		expect(screen.queryByRole('group', { name: 'Suggestions' })).not.toBeInTheDocument();
		expect(screen.getByRole('heading', { name: 'New chat' })).toBeInTheDocument();
		expect(await screen.findByText('Thinking…')).toBeInTheDocument();
		expect(goto).toHaveBeenCalledWith('/chat/c1', { reset: false });

		stream.send('chat', chat('tool_started', { tool: 'search_library', summary: 'query: cosy' }));
		stream.send('chat', chat('tool_finished', { tool: 'search_library', summary: '12 items' }));
		stream.send('chat', chat('token', { text: 'Try ' }));
		stream.send('chat', chat('token', { text: 'Padd' }));
		const live = await screen.findByRole('listitem', { name: 'Reply in progress' });
		await waitFor(() => expect(live).toHaveTextContent('Try Padd'));
		expect(live).toHaveTextContent('Searched Movies for “cosy” · 12 movies');
		expect(live).not.toHaveTextContent('search_library');

		stream.send('chat', chat('title', { title: 'Cosy movies' }));
		expect(await screen.findByRole('link', { name: 'Cosy movies' })).toHaveAttribute(
			'href',
			'/chat/c1'
		);
		expect(screen.getByRole('heading', { name: 'Cosy movies' })).toBeInTheDocument();

		stream.send('chat', chat('finished'));
		expect(await screen.findByText('Try Paddington.')).toBeInTheDocument();
		expect(screen.queryByRole('listitem', { name: 'Reply in progress' })).not.toBeInTheDocument();
		expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue('');
		const sent = seen.find((r) => r.url.endsWith('/conversations/c1/messages'))!;
		expect(await sent.json()).toEqual({ text: 'Something cosy' });
	});

	it('keeps the streamed words until the saved reply lands, then puts the draft below them', async () => {
		const saved = {
			status: 200,
			body: {
				...conv('c1', 'Heists'),
				messages: [
					msg('m1', 'user', 'Make a heist playlist'),
					msg('m2', 'assistant', '', [{ id: 't1', name: 'draft_proposal', input: {} }]),
					msg('m3', 'tool', 'raw result'),
					msg('m4', 'assistant', 'Rififi leads, for its silent break-in.')
				],
				drafts: [
					{
						id: 'd1',
						messageId: 'm2',
						createdAt: at,
						draft: { title: 'Heist Night', target: 'playlist', items: ['i1'] },
						items: [{ id: 'i1', title: 'Rififi', year: 1955 }]
					}
				]
			}
		};
		// The reload after the reply finishes waits until the test lets it go.
		let land = () => {};
		const held = new Promise<void>((r) => (land = r));
		let loads = 0;
		routes({
			'GET /api/v1/conversations/c1': async () => {
				if (++loads === 1) return detail('c1', [msg('m1', 'user', 'Make a heist playlist')]);
				await held;
				return saved;
			}
		});
		const { stream } = await start('c1');
		await screen.findByText('Make a heist playlist');
		stream.send('chat', chat('token', { text: 'Rififi leads, ' }));
		const live = await screen.findByRole('listitem', { name: 'Reply in progress' });
		await waitFor(() => expect(live).toHaveTextContent('Rififi leads,'));

		stream.send('chat', chat('finished'));
		await waitFor(() => expect(loads).toBe(2));
		expect(screen.getByText('Rififi leads,')).toBeInTheDocument();

		land();
		const card = await screen.findByRole('article', { name: 'Draft: Heist Night' });
		const answer = screen.getByRole('listitem', { name: 'Mithrandir' });
		expect(answer.lastElementChild).toBe(card);
		expect(answer).toHaveTextContent(/Rififi leads, for its silent break-in\.\s*Draft playlist/i);
		expect(screen.queryByRole('listitem', { name: 'Reply in progress' })).not.toBeInTheDocument();
	});

	it('says when a reply fails', async () => {
		routes({ 'GET /api/v1/conversations/c1': detail('c1', [msg('m1', 'user', 'Hi')]) });
		const { stream } = await start('c1');
		await screen.findByText('Hi');
		stream.send('chat', chat('failed', { error: 'model timed out' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('The reply failed: model timed out');
	});

	describe('while a reply runs', () => {
		const job = (id: string, status = 'queued') => ({
			id,
			type: 'chat.turn',
			status,
			attempts: 0,
			progressDone: 0,
			progressTotal: 0
		});
		const accepted = (id: string, text: string, jobId: string) => ({
			status: 202,
			body: { message: msg(id, 'user', text), job: job(jobId) }
		});
		const busy = (jobId: string) => ({
			status: 409,
			body: {
				status: 409,
				detail: 'a chat reply is still running; wait for it to finish',
				errors: [{ location: 'job', value: jobId }]
			}
		});
		const posts = (seen: Request[]) =>
			Promise.all(
				seen
					.filter((r) => r.method === 'POST' && r.url.endsWith('/conversations/c1/messages'))
					.map(async (r) => ((await r.clone().json()) as { text: string }).text)
			);
		async function type(text: string) {
			await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), {
				target: { value: text }
			});
			await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		}

		// A new chat's first reply shows its question before the turn ends:
		// its title comes after. A reply sent then waits for the turn's job.
		it('queues a message sent before the reply ends and sends it when its job ends', async () => {
			const question = 'Real expeditions or fictional adventures?';
			// The reload after the reply finishes waits until the test lets it go.
			let land = () => {};
			const held = new Promise<void>((r) => (land = r));
			let loads = 0;
			const seen = routes({
				'GET /api/v1/conversations/c1': async () => {
					if (++loads === 1) return detail('c1', []);
					await held;
					return detail('c1', [
						msg('m1', 'user', 'Exploring movies?'),
						msg('m2', 'assistant', question)
					]);
				},
				'POST /api/v1/conversations/c1/messages': [
					accepted('m1', 'Exploring movies?', 'j1'),
					accepted('m3', 'Fictional adventures', 'j2')
				]
			});
			const { stream } = await start('c1');
			await screen.findByRole('heading', { name: 'Heists' });
			await type('Exploring movies?');
			await screen.findByText('Thinking…');
			stream.send('job', job('j1', 'running'));
			stream.send('chat', chat('token', { text: question }));
			await screen.findByText(question);

			await type('Fictional adventures');
			const waiting = await screen.findByRole('listitem', { name: 'Not sent yet' });
			expect(waiting).toHaveTextContent('Fictional adventures');
			expect(waiting).toHaveTextContent('Waiting for the reply to finish');
			expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue('');
			expect(screen.queryByRole('alert')).not.toBeInTheDocument();

			stream.send('chat', chat('title', { title: 'Exploring movies' }));
			stream.send('chat', chat('finished'));
			await screen.findByRole('heading', { name: 'Exploring movies' });
			expect(await posts(seen)).toEqual(['Exploring movies?']);

			// The job ends before the reload lands: the message waits for it, so
			// the finished reply stays in view.
			stream.send('job', job('j1', 'succeeded'));
			await waitFor(() => expect(loads).toBe(2));
			expect(await posts(seen)).toEqual(['Exploring movies?']);
			expect(screen.getByText(question)).toBeInTheDocument();

			land();
			await waitFor(async () =>
				expect(await posts(seen)).toEqual(['Exploring movies?', 'Fictional adventures'])
			);
			await waitFor(() =>
				expect(screen.getAllByRole('listitem', { name: 'You' }).at(-1)).toHaveTextContent(
					'Fictional adventures'
				)
			);
			expect(screen.getByText(question)).toBeInTheDocument();
			expect(screen.queryByRole('listitem', { name: 'Not sent yet' })).not.toBeInTheDocument();
			expect(await screen.findByText('Thinking…')).toBeInTheDocument();
		});

		it('sends what was queued together, after a reply another tab started', async () => {
			const seen = routes({
				'GET /api/v1/conversations/c1': detail('c1', []),
				'POST /api/v1/conversations/c1/messages': [busy('j9'), accepted('m1', 'x', 'j10')]
			});
			await start('c1');
			await screen.findByRole('heading', { name: 'Heists' });
			await type('And comedies?');
			await waitFor(() =>
				expect(screen.getByRole('listitem', { name: 'Not sent yet' })).toHaveTextContent(
					'Waiting for the reply to finish'
				)
			);
			await type('Before 1970');
			expect(screen.getAllByRole('listitem', { name: 'Not sent yet' })).toHaveLength(2);
			expect(await posts(seen)).toEqual(['And comedies?']);

			FakeEventSource.last!.send('job', job('j9', 'succeeded'));
			await waitFor(async () =>
				expect(await posts(seen)).toEqual(['And comedies?', 'And comedies?\n\nBefore 1970'])
			);
		});

		it('sends again at once when the reply it waited for ended meanwhile', async () => {
			let tries = 0;
			const seen = routes({
				'GET /api/v1/conversations/c1': detail('c1', []),
				'POST /api/v1/conversations/c1/messages': () => {
					if (++tries > 1) return accepted('m1', 'And comedies?', 'j10');
					// The reply's end reaches the page before this refusal does.
					FakeEventSource.last!.send('job', job('j9', 'succeeded'));
					return busy('j9');
				}
			});
			await start('c1');
			await screen.findByRole('heading', { name: 'Heists' });
			await type('And comedies?');
			await waitFor(async () =>
				expect(await posts(seen)).toEqual(['And comedies?', 'And comedies?'])
			);
			expect(await screen.findByRole('listitem', { name: 'You' })).toHaveTextContent(
				'And comedies?'
			);
		});

		it('sends the next message when the reply ended before its send was answered', async () => {
			let answer = () => {};
			const held = new Promise<void>((r) => (answer = r));
			let tries = 0;
			const seen = routes({
				'GET /api/v1/conversations/c1': detail('c1', []),
				'POST /api/v1/conversations/c1/messages': async () => {
					if (++tries > 1) return accepted('m3', 'Before 1970', 'j2');
					await held;
					return accepted('m1', 'And comedies?', 'j1');
				}
			});
			const { stream } = await start('c1');
			await screen.findByRole('heading', { name: 'Heists' });
			await type('And comedies?');
			await type('Before 1970');
			await screen.findByRole('listitem', { name: 'Not sent yet' });
			stream.send('job', job('j1', 'succeeded'));
			answer();
			await waitFor(async () =>
				expect(await posts(seen)).toEqual(['And comedies?', 'Before 1970'])
			);
			await waitFor(() =>
				expect(screen.queryByRole('listitem', { name: 'Not sent yet' })).not.toBeInTheDocument()
			);
		});

		it('reads back a reply job that may have ended while the stream was down', async () => {
			let answer = () => {};
			const held = new Promise<void>((r) => (answer = r));
			let tries = 0;
			const seen = routes({
				'GET /api/v1/conversations/c1': detail('c1', []),
				'POST /api/v1/conversations/c1/messages': async () => {
					if (++tries > 1) return accepted('m3', 'Before 1970', 'j2');
					await held;
					return accepted('m1', 'And comedies?', 'j1');
				},
				'GET /api/v1/jobs/j1': { status: 200, body: { job: job('j1', 'succeeded') } }
			});
			const { stream } = await start('c1');
			await screen.findByRole('heading', { name: 'Heists' });
			await type('And comedies?');
			await type('Before 1970');
			// The stream drops and comes back; the job's end went out meanwhile.
			stream.send('ready', {});
			answer();
			await waitFor(async () =>
				expect(await posts(seen)).toEqual(['And comedies?', 'Before 1970'])
			);
			expect(seen.some((r) => r.url.endsWith('/api/v1/jobs/j1'))).toBe(true);
		});

		it('tries sending when a reply job cannot be read back after a reconnect', async () => {
			let answer = () => {};
			const held = new Promise<void>((r) => (answer = r));
			let tries = 0;
			const seen = routes({
				'GET /api/v1/conversations/c1': detail('c1', []),
				'POST /api/v1/conversations/c1/messages': async () => {
					if (++tries > 1) return accepted('m3', 'Before 1970', 'j2');
					await held;
					return accepted('m1', 'And comedies?', 'j1');
				},
				'GET /api/v1/jobs/j1': { status: 502, body: { status: 502, detail: 'bad gateway' } }
			});
			const { stream } = await start('c1');
			await screen.findByRole('heading', { name: 'Heists' });
			await type('And comedies?');
			await type('Before 1970');
			stream.send('ready', {});
			answer();
			await waitFor(async () =>
				expect(await posts(seen)).toEqual(['And comedies?', 'Before 1970'])
			);
		});

		it('sends a queued message even when the reload before it fails', async () => {
			let loads = 0;
			const seen = routes({
				'GET /api/v1/conversations/c1': () => {
					if (++loads > 1) throw new TypeError('network down');
					return detail('c1', []);
				},
				'POST /api/v1/conversations/c1/messages': [
					accepted('m1', 'And comedies?', 'j1'),
					accepted('m3', 'Before 1970', 'j2')
				]
			});
			const { stream } = await start('c1');
			await screen.findByRole('heading', { name: 'Heists' });
			await type('And comedies?');
			await screen.findByText('Thinking…');
			await type('Before 1970');
			stream.send('chat', chat('finished'));
			await waitFor(() => expect(loads).toBe(2));
			stream.send('job', job('j1', 'succeeded'));
			await waitFor(async () =>
				expect(await posts(seen)).toEqual(['And comedies?', 'Before 1970'])
			);
			expect(screen.queryByRole('alert')).not.toBeInTheDocument();
		});

		it('says why a message was refused and takes it back to edit, or removes it', async () => {
			routes({
				'GET /api/v1/conversations/c1': detail('c1', []),
				'POST /api/v1/conversations/c1/messages': {
					status: 422,
					body: { status: 422, detail: 'the message is too long for the chat model' }
				}
			});
			await start('c1');
			await screen.findByRole('heading', { name: 'Heists' });
			await type('A very long message');
			const refused = await screen.findByRole('listitem', { name: 'Not sent yet' });
			expect(within(refused).getByRole('alert')).toHaveTextContent(
				'Not sent: the message is too long for the chat model'
			);
			const box = screen.getByRole('textbox', { name: 'Message' });
			await fireEvent.input(box, { target: { value: 'Shorter' } });
			await fireEvent.click(within(refused).getByRole('button', { name: 'Edit' }));
			expect(box).toHaveValue('A very long message\n\nShorter');
			expect(screen.queryByRole('listitem', { name: 'Not sent yet' })).not.toBeInTheDocument();

			await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
			const again = await screen.findByRole('listitem', { name: 'Not sent yet' });
			await waitFor(() => expect(within(again).getByRole('alert')).toBeInTheDocument());
			await fireEvent.click(within(again).getByRole('button', { name: 'Remove' }));
			expect(screen.queryByRole('listitem', { name: 'Not sent yet' })).not.toBeInTheDocument();
			expect(box).toHaveValue('');
		});

		it('keeps a sent message through a reload read before it was saved', async () => {
			let release = () => {};
			const held = new Promise<void>((r) => (release = r));
			let loads = 0;
			routes({
				'GET /api/v1/conversations/c1': async () => {
					if (++loads === 1) return detail('c1', []);
					await held;
					return detail('c1', [msg('m0', 'assistant', 'Welcome back.')]);
				},
				'POST /api/v1/conversations/c1/messages': () => {
					// The stream reconnects; its reload reads the chat before the message lands.
					FakeEventSource.last!.send('ready', {});
					return accepted('m1', 'And comedies?', 'j1');
				}
			});
			await start('c1');
			await screen.findByRole('heading', { name: 'Heists' });
			await type('And comedies?');
			await screen.findByText('Thinking…');
			release();
			await screen.findByText('Welcome back.');
			expect(screen.getByRole('listitem', { name: 'You' })).toHaveTextContent('And comedies?');
		});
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
		const { stream } = await start('c1');
		await screen.findByText('Hi');
		stream.send('chat', chat('token', { text: 'Hel' }));
		await screen.findByText('Hel');
		stream.send('ready', {});
		expect(await screen.findByText('Hello there.')).toBeInTheDocument();
		expect(screen.queryByText('Hel')).not.toBeInTheDocument();
	});

	it('shows a draft below the reply that explains it and keeps it staged after reload', async () => {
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
		const { stream } = await start('c1');
		const card = await screen.findByRole('article', { name: 'Draft: Heist Night' });
		const before = (a: Node, b: Node) =>
			Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
		expect(before(screen.getByText('Drafted a list'), card)).toBe(true);
		expect(before(screen.getByText('Drafted it.'), card)).toBe(true);

		await fireEvent.click(within(card).getByRole('button', { name: 'Send to review' }));
		expect(await within(card).findByRole('link', { name: 'Open in Review' })).toHaveAttribute(
			'href',
			'/review/p9'
		);

		stream.send('ready', {});
		const again = await screen.findByRole('article', { name: 'Draft: Heist Night' });
		expect(within(again).getByText('In review')).toBeInTheDocument();
		expect(within(again).queryByRole('button', { name: 'Send to review' })).not.toBeInTheDocument();
	});

	it('deletes a conversation after confirming', async () => {
		const seen = routes({ 'DELETE /api/v1/conversations/c1': { status: 204 } });
		await start();
		await fireEvent.click(await screen.findByRole('button', { name: 'Delete Heists' }));
		const dialog = await screen.findByRole('dialog');
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));
		await waitFor(() =>
			expect(screen.queryByRole('link', { name: 'Heists' })).not.toBeInTheDocument()
		);
		expect(seen.some((r) => r.method === 'DELETE')).toBe(true);
	});

	it('lists conversations from every library under Today and Earlier with their library', async () => {
		routes({
			'GET /api/v1/conversations': list(
				conv('c2', 'Ghibli', 'l2', new Date(2026, 10, 26, 9, 0).toISOString()),
				conv('c1', 'Heists', 'l1', new Date(2026, 10, 25, 23, 0).toISOString())
			)
		});
		await start();
		const side = await screen.findByRole('navigation', { name: 'Conversations' });
		expect(within(side).getByRole('link', { name: 'New chat' })).toHaveAttribute('href', '/chat');
		const today = await within(side).findByRole('region', { name: 'Today' });
		const earlier = within(side).getByRole('region', { name: 'Earlier' });
		expect(within(today).getByRole('link', { name: 'Ghibli' })).toHaveAttribute('href', '/chat/c2');
		expect(within(today).getByText('Anime')).toBeInTheDocument();
		expect(within(earlier).getByRole('link', { name: 'Heists' })).toHaveAttribute(
			'href',
			'/chat/c1'
		);
		expect(within(earlier).getByText('Movies')).toBeInTheDocument();
	});

	it('heads an open chat with its title and library', async () => {
		routes({
			'GET /api/v1/conversations': list(conv('c2', 'Ghibli', 'l2')),
			'GET /api/v1/conversations/c2': {
				status: 200,
				body: { ...conv('c2', 'Ghibli', 'l2'), messages: [], drafts: [] }
			}
		});
		await start('c2');
		expect(await screen.findByRole('heading', { name: 'Ghibli' })).toBeInTheDocument();
		expect(screen.getByText('Anime · 9 movies')).toBeInTheDocument();
		expect(screen.getByRole('combobox', { name: 'Chat about' })).toHaveTextContent('Anime');
		expect(screen.getByRole('link', { name: 'Ghibli' })).toHaveAttribute('aria-current', 'page');
	});

	it('heads a chat started from a movie with its poster, and prefills the composer', async () => {
		routes({
			'GET /api/v1/conversations': list(conv('c3', '')),
			'GET /api/v1/conversations/c3': {
				status: 200,
				body: {
					...conv('c3', ''),
					seedItemId: 'i7',
					seed: { id: 'i7', title: 'The General', year: 1926 },
					messages: [],
					drafts: []
				}
			}
		});
		render(ChatWorkspace, { conversationId: 'c3', libraries, prompt: 'More like this', now });
		FakeEventSource.last!.send('ready', {});
		const seed = await screen.findByRole('link', { name: 'Started from The General' });
		expect(seed).toHaveAttribute('href', '/libraries/l1/items/i7');
		expect(seed.querySelector('img')).toHaveAttribute('src', '/api/v1/items/i7/poster?w=160');
		const composer = screen.getByRole('textbox', { name: 'Message' });
		expect(composer).toHaveValue('More like this');
		expect(composer).toHaveFocus();
	});

	it('heads a chat started from a collection with a link to it', async () => {
		routes({
			'GET /api/v1/conversations': list(conv('c4', '')),
			'GET /api/v1/conversations/c4': {
				status: 200,
				body: {
					...conv('c4', ''),
					seedOutputId: 'o2',
					seedOutput: { id: 'o2', kind: 'collection', title: 'Kung Fu' },
					messages: [],
					drafts: []
				}
			}
		});
		render(ChatWorkspace, { conversationId: 'c4', libraries, now });
		FakeEventSource.last!.send('ready', {});
		const seed = await screen.findByRole('link', { name: 'Started from Kung Fu' });
		expect(seed).toHaveAttribute('href', '/collections/o2');
	});

	it('starts a new chat when another library is picked in the composer', async () => {
		routes({
			'GET /api/v1/conversations/c1': detail('c1', [msg('m1', 'user', 'Hi')])
		});
		await start('c1');
		await screen.findByText('Hi');
		await pickOption(screen.getByRole('combobox', { name: 'Chat about' }), 'Anime');
		expect(localStorage.getItem('mithrandir.library')).toBe('l2');
		expect(goto).toHaveBeenCalledWith('/chat');
	});

	it('starts a new chat in the library picked in the composer', async () => {
		const seen = routes({
			'GET /api/v1/conversations': list(),
			'POST /api/v1/libraries/l2/conversations': {
				status: 201,
				body: { id: 'c9', libraryId: 'l2', title: '', createdAt: at, updatedAt: at }
			},
			'POST /api/v1/conversations/c9/messages': { status: 409, body: { detail: 'busy' } }
		});
		await start();
		expect(screen.getByText('Movies · 21 movies')).toBeInTheDocument();
		await pickOption(screen.getByRole('combobox', { name: 'Chat about' }), 'Anime');
		expect(await screen.findByText('Anime · 9 movies')).toBeInTheDocument();
		expect(goto).not.toHaveBeenCalledWith('/chat');
		await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), {
			target: { value: 'Something by Ghibli' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await screen.findByRole('alert');
		expect(seen.some((r) => r.url.endsWith('/libraries/l2/conversations'))).toBe(true);
	});

	it('opens a new chat on the last library used, unless a link names one', async () => {
		routes({ 'GET /api/v1/conversations': list() });
		localStorage.setItem('mithrandir.library', 'l2');
		const first = await start();
		expect(screen.getByRole('combobox', { name: 'Chat about' })).toHaveTextContent('Anime');
		expect(screen.getByText('Anime · 9 movies')).toBeInTheDocument();
		first.view.unmount();

		await start('', 'l1');
		expect(screen.getByRole('combobox', { name: 'Chat about' })).toHaveTextContent('Movies');
	});

	it('remembers the library picked for a new chat', async () => {
		routes({ 'GET /api/v1/conversations': list() });
		await start();
		expect(screen.getByRole('combobox', { name: 'Chat about' })).toHaveTextContent('Movies');
		await pickOption(screen.getByRole('combobox', { name: 'Chat about' }), 'Anime');
		expect(localStorage.getItem('mithrandir.library')).toBe('l2');
	});

	it('does not send on Enter while an input method is composing', async () => {
		const seen = routes({
			'GET /api/v1/conversations/c1': detail('c1', []),
			'POST /api/v1/conversations/c1/messages': { status: 500, body: {} }
		});
		await start('c1');
		await screen.findByRole('heading', { name: 'Heists' });
		const box = screen.getByRole('textbox', { name: 'Message' });
		await fireEvent.input(box, { target: { value: 'にほん' } });
		await fireEvent.keyDown(box, { key: 'Enter', isComposing: true });
		await fireEvent.keyDown(box, { key: 'Enter', keyCode: 229 });
		await fireEvent.keyDown(box, { key: 'Enter', shiftKey: true });
		const posts = () => seen.filter((r) => r.method === 'POST');
		expect(posts()).toHaveLength(0);
		await fireEvent.keyDown(box, { key: 'Enter' });
		await waitFor(() => expect(posts()).toHaveLength(1));
	});

	it('opens the conversation list as a drawer from the header and closes it on a pick', async () => {
		routes({ 'GET /api/v1/conversations': list(conv('c1', 'Heists'), conv('c2', 'Ghibli', 'l2')) });
		await start();
		await screen.findAllByRole('link', { name: 'Ghibli' });
		expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Conversations' }));
		const drawer = await screen.findByRole('dialog', { name: 'Conversations' });
		const link = within(drawer).getByRole('link', { name: 'Ghibli' });
		expect(link).toHaveAttribute('href', '/chat/c2');
		link.addEventListener('click', (e) => e.preventDefault());
		await fireEvent.click(link);
		await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
	});
	it('autocompletes @ with the library’s collections and sends the pick by ID', async () => {
		const output = (id: string, title: string, kind = 'collection', itemCount = 8) => ({
			id,
			libraryId: 'l1',
			kind,
			title,
			itemCount,
			posters: [],
			lastSyncedAt: null,
			createdAt: at,
			plexUrl: 'https://app.plex.tv/',
			autoApply: false
		});
		const seen = routes({
			'GET /api/v1/conversations/c1': detail('c1', []),
			'GET /api/v1/libraries/l1/outputs': {
				status: 200,
				body: {
					outputs: [
						output('o1', 'America First'),
						output('o2', 'Late night', 'playlist', 1),
						output('o3', 'Westerns')
					]
				}
			},
			'POST /api/v1/conversations/c1/messages': { status: 500, body: {} }
		});
		await start('c1');
		await screen.findByRole('heading', { name: 'Heists' });
		const box = screen.getByRole('textbox', { name: 'Message' }) as HTMLTextAreaElement;

		await fireEvent.input(box, { target: { value: 'Add more to my @' } });
		const menu = await screen.findByRole('listbox', { name: 'Mention' });
		expect(within(menu).getAllByRole('option')).toHaveLength(3);
		expect(screen.getByText('Collections and playlists in Movies')).toBeInTheDocument();
		expect(within(menu).getByRole('option', { name: /Late night/ })).toHaveTextContent(
			'Playlist · 1 movie'
		);

		await fireEvent.input(box, { target: { value: 'Add more to my @am' } });
		await waitFor(() => expect(within(menu).getAllByRole('option')).toHaveLength(1));
		await fireEvent.keyDown(box, { key: 'Enter' });
		expect(box.value).toBe('Add more to my @America First ');
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(0);
		expect(menu).not.toBeInTheDocument();

		await fireEvent.input(box, { target: { value: box.value + 'collection' } });
		await fireEvent.keyDown(box, { key: 'Enter' });
		await waitFor(() => expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1));
		const post = seen.find((r) => r.method === 'POST')!;
		expect(await post.json()).toEqual({
			text: 'Add more to my @[America First](output:o1) collection'
		});
		// The list loads once per library.
		expect(seen.filter((r) => r.url.endsWith('/outputs'))).toHaveLength(1);
	});

	it('sends two picked collections that share a title with their own IDs', async () => {
		const output = (id: string) => ({
			id,
			libraryId: 'l1',
			kind: 'collection',
			title: 'Westerns',
			itemCount: 2,
			posters: [],
			lastSyncedAt: null,
			createdAt: at,
			plexUrl: 'https://app.plex.tv/',
			autoApply: false
		});
		const seen = routes({
			'GET /api/v1/conversations/c1': detail('c1', []),
			'GET /api/v1/libraries/l1/outputs': {
				status: 200,
				body: { outputs: [output('o1'), output('o2')] }
			},
			'POST /api/v1/conversations/c1/messages': { status: 500, body: {} }
		});
		await start('c1');
		await screen.findByRole('heading', { name: 'Heists' });
		const box = screen.getByRole('textbox', { name: 'Message' }) as HTMLTextAreaElement;
		await fireEvent.input(box, { target: { value: 'Merge @' } });
		await within(await screen.findByRole('listbox', { name: 'Mention' })).findAllByRole('option');
		await fireEvent.keyDown(box, { key: 'ArrowDown' });
		await fireEvent.keyDown(box, { key: 'Enter' });
		await fireEvent.input(box, { target: { value: box.value + 'into @' } });
		await within(await screen.findByRole('listbox', { name: 'Mention' })).findAllByRole('option');
		await fireEvent.keyDown(box, { key: 'Enter' });
		expect(box.value).toBe('Merge @Westerns into @Westerns ');
		// Leading space and lines do not move the mentions off their films.
		await fireEvent.input(box, { target: { value: '\n  ' + box.value } });
		await fireEvent.keyDown(box, { key: 'Enter' });
		await waitFor(() => expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1));
		expect(await seen.find((r) => r.method === 'POST')!.json()).toEqual({
			text: 'Merge @[Westerns](output:o2) into @[Westerns](output:o1)'
		});
	});

	it('closes the @ list on Escape and says when nothing matches', async () => {
		routes({
			'GET /api/v1/conversations/c1': detail('c1', []),
			'GET /api/v1/libraries/l1/outputs': { status: 200, body: { outputs: [] } }
		});
		await start('c1');
		await screen.findByRole('heading', { name: 'Heists' });
		const box = screen.getByRole('textbox', { name: 'Message' });
		await fireEvent.input(box, { target: { value: '@' } });
		expect(
			await screen.findByText('Movies has no collections or playlists from Mithrandir yet.')
		).toBeVisible();
		await fireEvent.keyDown(box, { key: 'Escape' });
		expect(
			screen.queryByText('Movies has no collections or playlists from Mithrandir yet.')
		).not.toBeInTheDocument();
	});

	it('shows a sent mention as a link to the collection', async () => {
		routes({
			'GET /api/v1/conversations/c1': detail('c1', [
				msg('m1', 'user', 'More for @[America First](output:o1) please')
			])
		});
		await start('c1');
		const you = await screen.findByRole('listitem', { name: 'You' });
		expect(you).toHaveTextContent('More for @America First please');
		expect(within(you).getByRole('link', { name: '@America First' })).toHaveAttribute(
			'href',
			'/collections/o1'
		);
	});

	describe('chat model', () => {
		const model = (id: string, name: string, more: Record<string, unknown> = {}) => ({
			id,
			name,
			note: '',
			provider: 'Anthropic',
			local: false,
			default: false,
			picked: false,
			...more
		});
		const models = [
			model('1', 'Claude Sonnet', { note: 'Sharpest picks', default: true }),
			model('2', 'Qwen3 8B', { note: 'Quick answers', provider: 'Ollama', local: true })
		];
		async function startWith(props: Record<string, unknown>) {
			render(ChatWorkspace, { conversationId: '', libraries, now, ...props });
			FakeEventSource.last!.send('ready', {});
			await screen.findByRole('heading', { name: 'What would you like to watch?' });
		}

		it('hides the picker when an admin offers one model', async () => {
			routes();
			await startWith({ models: [models[0]] });
			expect(screen.queryByRole('combobox', { name: 'Chat model' })).not.toBeInTheDocument();
		});

		it('offers each model with its note and where it runs, and saves a pick for the person', async () => {
			const seen = routes({ 'PUT /api/v1/chat/model': { status: 204 } });
			await startWith({ models });

			const picker = screen.getByRole('combobox', { name: 'Chat model' });
			expect(picker).toHaveTextContent('Claude Sonnet');
			expect(await dropdownOptions(picker)).toEqual([
				'Claude Sonnet Default Sharpest picks · Anthropic cloud',
				'Qwen3 8B Quick answers · Runs on your network'
			]);
			const menu = await openDropdown(picker);
			expect(menu.parentElement).toHaveTextContent(
				'Cloud models send your chat to their provider. Your next reply uses the model you pick.'
			);
			expect(screen.queryByRole('link', { name: 'Choose the models people see' })).toBeNull();

			await pickOption(picker, /Qwen3 8B/);
			await waitFor(() => expect(picker).toHaveTextContent('Qwen3 8B'));
			const put = seen.find((r) => r.method === 'PUT');
			expect(await put!.json()).toEqual({ id: '2' });
		});

		it('opens on the person’s own pick and points an admin to Settings', async () => {
			routes();
			await startWith({
				models: [models[0], { ...models[1], picked: true }],
				admin: true
			});
			const picker = screen.getByRole('combobox', { name: 'Chat model' });
			expect(picker).toHaveTextContent('Qwen3 8B');
			await openDropdown(picker);
			expect(screen.getByRole('link', { name: 'Choose the models people see' })).toHaveAttribute(
				'href',
				'/settings/models'
			);
		});

		it('keeps the old pick and says why when a pick fails', async () => {
			routes({ 'PUT /api/v1/chat/model': { status: 404, body: { detail: 'no such chat model' } } });
			await startWith({ models });
			const picker = screen.getByRole('combobox', { name: 'Chat model' });
			await pickOption(picker, /Qwen3 8B/);
			expect(await screen.findByRole('alert')).toHaveTextContent(
				'That model is no longer offered.'
			);
			expect(picker).toHaveTextContent('Claude Sonnet');
		});

		it('saves one pick at a time and holds Send until it is saved', async () => {
			let save = () => {};
			const seen = routes({
				'PUT /api/v1/chat/model': () =>
					new Promise<Reply>((done) => (save = () => done({ status: 204 })))
			});
			await startWith({ models });
			const picker = screen.getByRole('combobox', { name: 'Chat model' });
			await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), {
				target: { value: 'Something quiet' }
			});
			await pickOption(picker, /Qwen3 8B/);
			await waitFor(() => expect(picker).toBeDisabled());
			expect(screen.getByRole('button', { name: 'Send' })).toBeDisabled();
			save();
			await waitFor(() => expect(picker).toBeEnabled());
			expect(screen.getByRole('button', { name: 'Send' })).toBeEnabled();
			expect(seen.filter((r) => r.method === 'PUT')).toHaveLength(1);
		});

		it('puts the old pick back when the connection drops', async () => {
			routes({
				'PUT /api/v1/chat/model': () => {
					throw new TypeError('Failed to fetch');
				}
			});
			await startWith({ models });
			const picker = screen.getByRole('combobox', { name: 'Chat model' });
			await pickOption(picker, /Qwen3 8B/);
			expect(await screen.findByRole('alert')).toHaveTextContent(
				'Could not switch the chat model. Check your connection and try again.'
			);
			expect(picker).toHaveTextContent('Claude Sonnet');
			expect(picker).toBeEnabled();
		});

		it('puts the model under the chat box, leaving the box to the library, words and Send', async () => {
			routes();
			await startWith({ models });
			const box = screen.getByRole('button', { name: 'Send' }).parentElement!;
			expect(box).toContainElement(screen.getByRole('textbox', { name: 'Message' }));
			expect(box).not.toContainElement(screen.getByRole('combobox', { name: 'Chat model' }));
		});

		it('keeps the model and how full the chat is on one line under the box in a chat', async () => {
			routes({
				'GET /api/v1/conversations/c1': {
					status: 200,
					body: {
						...detail('c1', [msg('m1', 'user', 'Hi')]).body,
						context: {
							percent: 26,
							model: 'Claude Sonnet',
							window: 16384,
							windowSet: true,
							instructions: 1000,
							words: 90,
							tools: 427,
							room: 5737,
							reserved: 10647,
							titles: 0,
							wordsOnly: 0,
							dropped: 0
						}
					}
				}
			});
			render(ChatWorkspace, { conversationId: 'c1', libraries, now, models });
			FakeEventSource.last!.send('ready', {});
			const gauge = await screen.findByRole('button', { name: 'Context 26% full' });
			const picker = screen.getByRole('combobox', { name: 'Chat model' });
			const box = screen.getByRole('button', { name: 'Send' }).parentElement!;
			expect(box).not.toContainElement(picker);
			expect(box).not.toContainElement(gauge);
			expect(gauge.parentElement).toContainElement(picker);
			expect(picker.compareDocumentPosition(gauge) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
			expect(screen.getByRole('textbox', { name: 'Message' })).not.toHaveClass('basis-full');
		});
	});
});
