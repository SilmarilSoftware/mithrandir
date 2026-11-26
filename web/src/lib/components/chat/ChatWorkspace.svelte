<script lang="ts">
	import { api, problemDetail } from '$lib/api/client';
	import type { components } from '$lib/api/schema';
	import { subscribeChat, type ChatEvent, type Job } from '$lib/events';
	import EmptyState from '../shell/EmptyState.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import Button from '../ui/Button.svelte';
	import Dialog from '../ui/Dialog.svelte';
	import ConversationList from './ConversationList.svelte';
	import type { ChatDraft } from './draft';
	import IndexNotice from './IndexNotice.svelte';
	import MessageView from './MessageView.svelte';
	import { applyChat, newTurn, type Turn } from './turn';

	type Conversation = components['schemas']['ConversationSummary'];
	type Message = components['schemas']['ChatMessageJSON'];
	type IndexStatus = components['schemas']['IndexStatusOutputBody'];

	let { libraryId }: { libraryId: string } = $props();

	let conversations = $state<Conversation[]>([]);
	let current = $state('');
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

	async function loadList() {
		const { data, error } = await api.GET('/api/v1/libraries/{id}/conversations', {
			params: { path: { id: libraryId } }
		});
		if (data) conversations = data.conversations ?? [];
		else failure = problemDetail(error, 'Could not load your conversations.');
	}

	async function loadIndex() {
		const { data } = await api.GET('/api/v1/libraries/{id}/index', {
			params: { path: { id: libraryId } }
		});
		if (data) index = data;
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
		void loadConversation();
	}

	function startNew() {
		[current, messages, drafts, turn, sendError] = ['', [], [], null, ''];
		loads++;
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
			[current, conversations] = [
				data.id,
				[data, ...conversations.filter((c) => c.id !== data.id)]
			];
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
	function onready() {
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
		if (c.id === current) startNew();
	}

	function onkeydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey) send(e);
	}

	$effect(() => subscribeChat(onchat, onready, onjob));
</script>

<div class="grid gap-6 md:grid-cols-[16rem_1fr]">
	<ConversationList
		{conversations}
		{current}
		onopen={open}
		onnew={startNew}
		ondelete={(c) => ([deleting, confirming] = [c, true])}
	/>

	<section aria-label="Chat" class="flex min-w-0 flex-col gap-4">
		{#if index}<IndexNotice {libraryId} status={index} />{/if}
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
			<EmptyState title="Ask about this library">
				Ask for films by mood, theme or people, and Mithrandir searches the library for you.
			</EmptyState>
		{/if}

		{#if turn?.error}<ErrorState message={`The reply failed: ${turn.error}`} />{/if}
		{#if sendError}<ErrorState message={sendError} />{/if}

		<form onsubmit={send} class="flex items-end gap-2">
			<textarea
				bind:value={text}
				{onkeydown}
				aria-label="Message"
				placeholder="Ask about this library"
				rows="2"
				class="min-w-0 flex-1 resize-y rounded-md border bg-surface px-3 py-2 text-sm placeholder:text-muted-fg"
			></textarea>
			<Button type="submit" disabled={sending || !text.trim()}>Send</Button>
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
