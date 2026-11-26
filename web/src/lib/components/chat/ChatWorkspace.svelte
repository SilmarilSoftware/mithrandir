<script lang="ts">
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '$lib/api/client';
	import type { components } from '$lib/api/schema';
	import { subscribeChat, type ChatEvent, type Job } from '$lib/events';
	import { nav, selectLibrary, switcherLibraries } from '$lib/shell/nav.svelte';
	import EmptyState from '../shell/EmptyState.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import PageHeader from '../shell/PageHeader.svelte';
	import Button from '../ui/Button.svelte';
	import Dialog from '../ui/Dialog.svelte';
	import ConversationList from './ConversationList.svelte';
	import { libraryLine } from './conversations';
	import type { ChatDraft } from './draft';
	import IndexNotice from './IndexNotice.svelte';
	import MessageView from './MessageView.svelte';
	import { applyChat, newTurn, type Turn } from './turn';

	type Conversation = components['schemas']['ConversationInLibrary'];
	type Message = components['schemas']['ChatMessageJSON'];
	type IndexStatus = components['schemas']['IndexStatusOutputBody'];
	type Library = components['schemas']['Library'];

	let {
		conversationId,
		libraries,
		now = () => new Date()
	}: {
		/** The conversation the URL opens, or '' for a new chat. */
		conversationId: string;
		/** Every library of the user, for the header and the picker. */
		libraries: Library[];
		now?: () => Date;
	} = $props();

	let conversations = $state<Conversation[]>([]);
	let current = $state('');
	// The open conversation's library and title, from its detail, for one
	// that is not on the loaded page of the list.
	let opened = $state({ libraryId: '', title: '' });
	let messages = $state<Message[]>([]);
	let drafts = $state<ChatDraft[]>([]);
	let turn = $state<Turn | null>(null);
	let index = $state<IndexStatus | null>(null);
	let failure = $state('');
	let sendError = $state('');
	let text = $state('');
	let sending = $state(false);
	let deleting = $state<Conversation | null>(null);
	let confirming = $state(false);

	// A chat belongs to one library: the open conversation's, or for a new
	// chat the library selected in the top bar or the composer.
	const listed = $derived(conversations.find((c) => c.id === current));
	const libraryId = $derived(current ? (listed?.libraryId ?? opened.libraryId) : nav.libraryId);
	const library = $derived(libraries.find((l) => l.id === libraryId));
	const title = $derived(current ? listed?.title || opened.title || 'New chat' : 'New chat');
	// The picker offers the libraries the switcher does, and the open
	// conversation's even when it is turned off.
	const choices = $derived(
		switcherLibraries(libraries).concat(
			library && !switcherLibraries(libraries).includes(library) ? [library] : []
		)
	);

	async function loadList() {
		const { data, error } = await api.GET('/api/v1/conversations');
		if (data) conversations = data.conversations ?? [];
		else failure = problemDetail(error, 'Could not load your conversations.');
	}

	let indexLoads = 0;
	async function loadIndex() {
		const n = ++indexLoads;
		const id = libraryId;
		if (!id) return;
		const { data } = await api.GET('/api/v1/libraries/{id}/index', {
			params: { path: { id } }
		});
		if (n === indexLoads && data) index = data;
	}

	// Only the newest load lands, so a slow answer never overwrites a newer
	// one or another conversation's.
	let loads = 0;
	async function loadConversation() {
		const n = ++loads;
		if (!current) return;
		const { data, error } = await api.GET('/api/v1/conversations/{id}', {
			params: { path: { id: current } }
		});
		if (n !== loads) return;
		if (!data) {
			failure = problemDetail(error, 'Could not load this conversation.');
			return;
		}
		messages = data.messages ?? [];
		drafts = data.drafts ?? [];
		opened = { libraryId: data.libraryId, title: data.title };
		// The top bar follows the open chat, when it offers its library.
		if (nav.libraries.some((l) => l.id === data.libraryId) && nav.libraryId !== data.libraryId)
			selectLibrary(data.libraryId);
		// The saved messages now hold the turn's reply, unless it is still running.
		if (turn?.done && !turn.error) turn = null;
		else if (turn && answered(turn.messageId)) turn = null;
	}

	// A turn is over once an assistant message without tool calls follows
	// the user message it answers.
	function answered(messageId: string) {
		const at = messages.findIndex((m) => m.id === messageId);
		return (
			at >= 0 && messages.slice(at + 1).some((m) => m.role === 'assistant' && !m.toolCalls?.length)
		);
	}

	function open(id: string) {
		[current, messages, drafts, turn, sendError] = [id, [], [], null, ''];
		opened = { libraryId: '', title: '' };
		if (subscribed) void loadConversation();
	}

	function startNew() {
		[current, messages, drafts, turn, sendError] = ['', [], [], null, ''];
		opened = { libraryId: '', title: '' };
		loads++;
	}

	// Picking another library starts a new chat in it.
	function pickLibrary(id: string) {
		selectLibrary(id);
		if (current && id !== libraryId) void goto(resolve('/chat'));
	}

	async function send(e: Event) {
		e.preventDefault();
		const body = text.trim();
		if (!body || sending) return;
		sending = true;
		sendError = '';
		if (!current) {
			const { data, error } = await api.POST('/api/v1/libraries/{id}/conversations', {
				params: { path: { id: libraryId } },
				body: {}
			});
			if (!data) {
				[sending, sendError] = [false, problemDetail(error, 'Could not start a conversation.')];
				return;
			}
			const started = { ...data, libraryTitle: library?.title ?? '' };
			[current, opened, conversations] = [
				data.id,
				{ libraryId: data.libraryId, title: data.title },
				[started, ...conversations.filter((c) => c.id !== data.id)]
			];
			// The address follows the new chat; the page stays mounted.
			void goto(resolve(`/chat/${data.id}`), { keepFocus: true, noScroll: true });
		}
		const { data, error, response } = await api.POST('/api/v1/conversations/{id}/messages', {
			params: { path: { id: current } },
			body: { text: body }
		});
		sending = false;
		if (!data) {
			sendError =
				response.status === 409
					? problemDetail(
							error,
							'Mithrandir is still answering another message. Send this once it finishes.'
						)
					: problemDetail(error, 'Could not send your message.');
			return;
		}
		text = '';
		if (!messages.some((m) => m.id === data.message.id)) messages = [...messages, data.message];
		if (turn?.messageId !== data.message.id) turn = newTurn(data.message.id);
	}

	function onchat(e: ChatEvent) {
		if (e.kind === 'title') {
			conversations = conversations.map((c) =>
				c.id === e.conversationId ? { ...c, title: e.title ?? '' } : c
			);
		}
		if (e.conversationId !== current) return;
		turn = applyChat(turn, e);
		if (e.kind === 'finished' || e.kind === 'failed') {
			void loadConversation();
			void loadList();
		}
	}

	// After a reconnect the stream has missed events: drop what was streamed
	// and reload, since the turn saves its calls and reply as it goes.
	// Loads wait for the stream, so no event between a load and the
	// subscription is lost.
	let subscribed = false;
	function onready() {
		subscribed = true;
		if (turn && !turn.done) turn = { ...turn, text: '', tools: [] };
		void loadList();
		void loadIndex();
		void loadConversation();
	}

	function onjob(job: Job) {
		if (job.type === 'index.library') void loadIndex();
	}

	async function remove() {
		const c = deleting;
		confirming = false;
		if (!c) return;
		const { error, response } = await api.DELETE('/api/v1/conversations/{id}', {
			params: { path: { id: c.id } }
		});
		if (!response.ok) {
			failure = problemDetail(error, 'Could not delete the conversation.');
			return;
		}
		conversations = conversations.filter((x) => x.id !== c.id);
		if (c.id === current) {
			startNew();
			void goto(resolve('/chat'));
		}
	}

	function onkeydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey) send(e);
	}

	$effect(() => subscribeChat(onchat, onready, onjob));

	// The URL picks the conversation: a link in the list, back and forward.
	$effect(() => {
		const id = conversationId;
		untrack(() => {
			if (id === current) return;
			if (id) open(id);
			else startNew();
		});
	});

	// The index notice is about the chat's library.
	$effect(() => {
		void libraryId;
		untrack(() => {
			index = null;
			if (subscribed) void loadIndex();
		});
	});
</script>

<div class="grid gap-6 md:grid-cols-[16rem_1fr]">
	<ConversationList
		{conversations}
		{current}
		{now}
		ondelete={(c) => ([deleting, confirming] = [c, true])}
	/>

	<section aria-label="Chat" class="flex min-w-0 flex-col gap-4">
		<PageHeader {title} description={library ? libraryLine(library) : listed?.libraryTitle} />
		{#if index && libraryId}<IndexNotice {libraryId} status={index} />{/if}
		{#if failure}<ErrorState message={failure} onretry={() => ((failure = ''), onready())} />{/if}

		{#if messages.length || turn}
			<MessageView
				{messages}
				{drafts}
				{turn}
				onstaged={(id, proposalId) =>
					(drafts = drafts.map((d) => (d.id === id ? { ...d, proposalId } : d)))}
			/>
		{:else}
			<EmptyState title={`Ask about ${library?.title ?? 'this library'}`}>
				Ask for films by mood, theme or people, and Mithrandir searches the library for you.
			</EmptyState>
		{/if}

		{#if turn?.error}<ErrorState message={`The reply failed: ${turn.error}`} />{/if}
		{#if sendError}<ErrorState message={sendError} />{/if}

		<form onsubmit={send} class="flex flex-col gap-2 rounded-2xl border bg-surface p-3">
			<textarea
				bind:value={text}
				{onkeydown}
				aria-label="Message"
				placeholder={`Ask about ${library?.title ?? 'this library'}`}
				rows="2"
				class="min-w-0 resize-y bg-transparent px-1 py-1 text-sm placeholder:text-muted-fg focus:outline-none"
			></textarea>
			<div class="flex items-center justify-between gap-2">
				<select
					aria-label="Chat about"
					class="h-8 max-w-48 min-w-0 truncate rounded-full border bg-raised px-3 text-xs font-medium"
					value={libraryId}
					onchange={(e) => pickLibrary(e.currentTarget.value)}
				>
					{#each choices as l (l.id)}
						<option value={l.id}>{l.title}</option>
					{/each}
				</select>
				<Button type="submit" disabled={sending || !text.trim() || !libraryId}>Send</Button>
			</div>
		</form>
	</section>
</div>

<Dialog
	bind:open={confirming}
	title="Delete this conversation?"
	description="Its messages and drafts are removed. Proposals already staged from it stay."
>
	{#snippet footer()}
		<Button variant="outline" onclick={() => (confirming = false)}>Cancel</Button>
		<Button variant="danger" onclick={remove}>Delete</Button>
	{/snippet}
</Dialog>
