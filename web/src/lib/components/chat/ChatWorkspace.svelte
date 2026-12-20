<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { afterNavigate, goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import { demoChatRefusal, showDemoRefusal } from '#lib/demo.svelte.ts';
	import type { components } from '#lib/api/schema.js';
	import { subscribeChat, type ChatEvent, type Job } from '#lib/events.ts';
	import { session } from '#lib/session.svelte.ts';
	import {
		defaultLibrary,
		offeredLibraries,
		rememberLibrary,
		storedLibrary
	} from '#lib/shell/nav.svelte.ts';
	import Poster from '../poster/Poster.svelte';
	import EmptyState from '../shell/EmptyState.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import Wizard from '../shell/Wizard.svelte';
	import ChatStarters from './ChatStarters.svelte';
	import LibraryInspiration from './LibraryInspiration.svelte';
	import Button from '../ui/Button.svelte';
	import Dialog from '../ui/Dialog.svelte';
	import LibraryPicker from '../ui/LibraryPicker.svelte';
	import Sheet from '../ui/Sheet.svelte';
	import ChatModelPicker from './ChatModelPicker.svelte';
	import ContextGauge from './ContextGauge.svelte';
	import { trimLine, type ChatContext } from './context';
	import ConversationList from './ConversationList.svelte';
	import { libraryNames } from '#lib/library/names.ts';
	import { nouns } from '#lib/library/nouns.ts';
	import { libraryLine, librarySize } from './conversations';
	import type { ChatDraft } from './draft';
	import { followEnd } from './follow';
	import IndexNotice from './IndexNotice.svelte';
	import MentionInput from './MentionInput.svelte';
	import { encodeMentions, unsendMentions, type Mention } from './mentions';
	import MessageView from './MessageView.svelte';
	import { applyChat, newTurn, type Turn } from './turn';
	import { busyJob, nextBatch, type Queued } from './queue';

	type Conversation = components['schemas']['ConversationInLibrary'];
	type Message = components['schemas']['ChatMessageJSON'];
	type IndexStatus = components['schemas']['IndexStatusOutputBody'];
	type Library = components['schemas']['Library'];
	type Seed = components['schemas']['ItemSummary'];
	type ChatModel = components['schemas']['ChatModelChoice'];
	type SeedOutput = components['schemas']['SeedOutputJSON'];

	let {
		conversationId,
		libraries,
		ownedConnections = [],
		wanted = '',
		prompt = '',
		debug = false,
		models: offered = [],
		admin = false,
		now = () => new Date()
	}: {
		/** The conversation the URL opens, or '' for a new chat. */
		conversationId: string;
		/** Every library of the user, for the header and the picker. */
		libraries: Library[];
		/** Only a server owner can make collections. Other users can make playlists. */
		ownedConnections?: string[];
		/** The library a ?library= link names for a new chat, or ''. */
		wanted?: string;
		/** Text a ?prompt= link puts in the composer, ready to send or edit. */
		prompt?: string;
		/** Whether each turn offers a Debug button, for an admin who turned it on. */
		debug?: boolean;
		/** The chat models an admin offers; with more than one, Send gets a picker. */
		models?: ChatModel[];
		/** Whether the user is an admin, who can change which models are offered. */
		admin?: boolean;
		now?: () => Date;
	} = $props();

	let conversations = $state<Conversation[]>([]);
	let current = $state('');
	// The open conversation's library and title, from its detail, for one
	// that is not on the loaded page of the list, and the film or collection
	// it started from.
	let opened = $state<{
		libraryId: string;
		title: string;
		seed?: Seed;
		seedOutput?: SeedOutput;
	}>({
		libraryId: '',
		title: ''
	});
	let messages = $state<Message[]>([]);
	let drafts = $state<ChatDraft[]>([]);
	// How the open chat's next message fills the picked model's window.
	let context = $state<ChatContext | undefined>();
	let turn = $state<Turn | null>(null);
	let index = $state<IndexStatus | null>(null);
	let failure = $state('');
	let sendError = $state('');
	// svelte-ignore state_referenced_locally
	let text = $state(prompt);
	// The collections and playlists picked with @ in the composer.
	let mentions = $state<Mention[]>([]);
	let mentionInput: MentionInput;
	let suggested = '';
	let composer: HTMLTextAreaElement | undefined = $state();
	// A new chat is being started for the first message.
	let starting = $state(false);
	// Messages wait here while a reply runs, since the server answers one
	// message of a person's at a time, then go to their chat together.
	let queue = $state<Queued[]>([]);
	let queued = 0;
	let flushing = false;
	// The person's chat reply job that is running, as far as the page knows,
	// and the ones it has seen end. A reply's words can finish before its job
	// does (a new chat's title comes after them), and only the job's end
	// frees the server for the next message.
	let running = '';
	// How often the stream has connected: a job that ends while it is down
	// ends unseen.
	let connects = 0;
	const ended: Record<string, true> = {};
	// The reload after a reply finished, which a queued message waits for so
	// the finished reply never blinks out under the next one. A reload that
	// fails holds nothing up.
	let reloading: Promise<void> = Promise.resolve();
	// svelte-ignore state_referenced_locally
	let models = $state(offered);
	// A picked model is saved before a message can go to it.
	let picking = $state(false);
	const choosing = $derived(models.length > 1);
	// On a phone a new chat's library pill drops its film count when the
	// model picker shares its row, so neither is cut short.
	let wide = $state(true);
	$effect(() => {
		if (typeof matchMedia !== 'function') return;
		const q = matchMedia('(min-width: 40rem)');
		const update = () => (wide = q.matches);
		update();
		q.addEventListener('change', update);
		return () => q.removeEventListener('change', update);
	});
	let deleting = $state<Conversation | null>(null);
	let confirming = $state(false);
	// On a phone the conversation list is a drawer opened from the header.
	let drawer = $state(false);

	// A new chat's library: picked in the composer, opening on the one a link
	// names or else the last library this browser used.
	// svelte-ignore state_referenced_locally
	let picked = $state(defaultLibrary(offeredLibraries(libraries), wanted || storedLibrary()));

	// A chat belongs to one library: the open conversation's, or for a new
	// chat the composer's.
	const listed = $derived(conversations.find((c) => c.id === current));
	const libraryId = $derived(current ? (listed?.libraryId ?? opened.libraryId) : picked);
	const library = $derived(libraries.find((l) => l.id === libraryId));
	// Starting a conversation moves the composer. Typing or prefilling it does not.
	const welcome = $derived(!current && !conversationId);
	const waiting = $derived(queue.filter((q) => q.conversationId === current));
	const showHistory = $derived(!welcome || conversations.length > 0);
	const title = $derived(current ? listed?.title || opened.title || 'New chat' : 'New chat');
	// The picker offers the libraries the switcher does, and the open
	// conversation's even when it is turned off.
	const choices = $derived(
		offeredLibraries(libraries).concat(
			library && !offeredLibraries(libraries).includes(library) ? [library] : []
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
		// A message sent after the reload was read stays until the next one.
		const sent = messages.find((m) => m.id === turn?.messageId);
		messages = data.messages ?? [];
		if (sent && !messages.some((m) => m.id === sent.id)) messages = [...messages, sent];
		drafts = data.drafts ?? [];
		context = data.context;
		opened = {
			libraryId: data.libraryId,
			title: data.title,
			seed: data.seed,
			seedOutput: data.seedOutput
		};
		// A new chat from here opens on the open chat's library, when it is offered.
		if (offeredLibraries(libraries).some((l) => l.id === data.libraryId)) picked = data.libraryId;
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

	// A prompt belongs to the chat and library it came from. Keep the
	// person's own words, but never transfer a picked collection ID.
	function leaveSuggestion() {
		if (text === suggested) text = '';
		suggested = '';
		mentions = [];
	}

	function open(id: string) {
		leaveSuggestion();
		[current, messages, drafts, turn, sendError, context] = [id, [], [], null, '', undefined];
		opened = { libraryId: '', title: '' };
		if (subscribed) void loadConversation();
	}

	function startNew() {
		leaveSuggestion();
		[current, messages, drafts, turn, sendError, context] = ['', [], [], null, '', undefined];
		opened = { libraryId: '', title: '' };
		loads++;
	}

	// Picking another library starts a new chat in it, and becomes the
	// default next time.
	function pickLibrary(id: string) {
		if (id === libraryId) return;
		leaveSuggestion();
		const switching = current;
		picked = id;
		rememberLibrary(id);
		if (switching) void goto(resolve('chat'));
	}

	const demoPrompts = $derived(session.demo ? (session.demo.prompts ?? []) : undefined);

	// Suggestions only fill the box. In the public demo each scripted question
	// uses its own conversation, so an existing reply offers a fresh chat.
	async function suggest(idea: string) {
		if (current && session.demo) await goto(resolve('chat'), { reset: false });
		({ text, mentions } = unsendMentions(idea));
		suggested = text;
		await tick();
		composer?.focus();
		composer?.setSelectionRange(text.length, text.length);
	}

	async function send(e: Event) {
		e.preventDefault();
		const body = text.trim();
		if (!body || starting || picking) return;
		const sent = encodeMentions(text, mentions).trim();
		// The public demo refuses any other question; say so before sending
		// it, or starting a chat it would leave empty.
		if (session.demo && !(session.demo.prompts ?? []).includes(sent)) {
			showDemoRefusal(demoChatRefusal);
			return;
		}
		sendError = '';
		if (!current) {
			starting = true;
			const { data, error } = await api.POST('/api/v1/libraries/{id}/conversations', {
				params: { path: { id: libraryId } },
				body: {}
			});
			starting = false;
			if (!data) {
				sendError = problemDetail(error, 'Could not start a conversation.');
				return;
			}
			const started = { ...data, libraryTitle: library?.title ?? '' };
			[current, opened, conversations] = [
				data.id,
				{ libraryId: data.libraryId, title: data.title },
				[started, ...conversations.filter((c) => c.id !== data.id)]
			];
			// The address follows the new chat; the page stays mounted.
			void goto(resolve(`chat/${data.id}`), { reset: false });
		}
		queue = [...queue, { id: ++queued, conversationId: current, text: sent, sending: false }];
		[text, mentions, suggested] = ['', [], ''];
		void flush();
	}

	// Sends the waiting messages of the chat first in line as one message,
	// unless a reply is running. A refusal because one is running keeps
	// them waiting for its end; any other refusal stays on them, to edit.
	async function flush() {
		// The public demo answers only its listed questions one at a time.
		const batch = nextBatch(queue, !!session.demo);
		if (flushing || running || !batch.length) return;
		flushing = true;
		const ids = new Set(batch.map((q) => q.id));
		const connected = connects;
		const to = batch[0].conversationId;
		const mark = (change: Partial<Queued>) =>
			(queue = queue.map((q) => (ids.has(q.id) ? { ...q, ...change } : q)));
		mark({ sending: true });
		try {
			if (to === current) await reloading;
			const { data, error, response } = await api.POST('/api/v1/conversations/{id}/messages', {
				params: { path: { id: to } },
				// Each mention is written into its message, so joining keeps them.
				body: { text: batch.map((q) => q.text).join('\n\n') }
			});
			const job = response.status === 409 ? busyJob(error) : '';
			if (data) {
				queue = queue.filter((q) => !ids.has(q.id));
				if (!ended[data.job.id]) wait(data.job.id, connected);
				if (to === current && !messages.some((m) => m.id === data.message.id))
					messages = [...messages, data.message];
				if (to === current && turn?.messageId !== data.message.id) turn = newTurn(data.message.id);
			} else if (job) {
				mark({ sending: false });
				if (!ended[job]) wait(job, connected);
			} else mark({ sending: false, error: problemDetail(error, 'Could not send your message.') });
		} catch {
			mark({ sending: false, error: 'Could not send your message.' });
		} finally {
			flushing = false;
		}
		// Others may go now: after a refusal of another kind, or when the
		// reply this one started or waited for has ended meanwhile.
		if (!running) void flush();
	}

	// Holds the queue until the reply job id ends. If the stream reconnected
	// since the send went out, its end may have passed unseen, so the job is
	// read back. A read that fails lets the queue try to send: a reply still
	// running refuses it and names its job again, now over a stream that
	// works.
	function wait(id: string, connected: number) {
		running = id;
		if (connects === connected) return;
		const unsure = () => {
			if (running !== id) return;
			running = '';
			void flush();
		};
		void api
			.GET('/api/v1/jobs/{id}', { params: { path: { id } } })
			.then(({ data }) => {
				const job = data?.job;
				if (job?.id !== id) unsure();
				else if (job.status === 'succeeded' || job.status === 'failed') onjob(job);
			})
			.catch(unsure);
	}

	// Edit takes a waiting message back into the composer, before what is
	// typed there; Remove drops it.
	function unqueue(id: number, edit: boolean) {
		const q = queue.find((x) => x.id === id);
		if (!q || q.sending) return;
		queue = queue.filter((x) => x.id !== id);
		if (!edit) return;
		const typed = encodeMentions(text, mentions).trim();
		({ text, mentions } = unsendMentions(typed ? `${q.text}\n\n${typed}` : q.text));
		composer?.focus();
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
			reloading = loadConversation().catch(() => {});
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
		connects++;
		if (turn && !turn.done) turn = { ...turn, text: '', tools: [] };
		void loadList();
		void loadIndex();
		reloading = loadConversation().catch(() => {});
		// The running reply may have ended unseen; a send that finds it still
		// running learns so.
		running = '';
		void flush();
	}

	function onjob(job: Job) {
		if (job.type === 'index.library') void loadIndex();
		if (job.type !== 'chat.turn') return;
		if (job.status === 'succeeded' || job.status === 'failed') {
			ended[job.id] = true;
			if (running === job.id) running = '';
			void flush();
		} else if (!ended[job.id]) running = job.id;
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
		queue = queue.filter((q) => q.conversationId !== c.id);
		if (c.id === current) {
			startNew();
			void goto(resolve('chat'));
		}
	}

	$effect(() => subscribeChat(onchat, onready, onjob));

	// Opening a chat, from the list, a link, back or a reload, lands on its
	// latest message, and stays there as the conversation loads and lays out.
	const follow = followEnd();
	afterNavigate(() => {
		if (!welcome) follow.jump();
	});

	// A prefilled composer gets the cursor, after its text.
	$effect(() => {
		if (!prompt || !composer) return;
		composer.focus();
		composer.setSelectionRange(composer.value.length, composer.value.length);
	});

	// The URL picks the conversation: a link in the list, back and forward.
	$effect(() => {
		const id = conversationId;
		untrack(() => {
			drawer = false;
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

{#snippet list()}
	<ConversationList
		{conversations}
		{libraries}
		{current}
		{now}
		ondelete={(c) => ([deleting, confirming] = [c, true])}
	/>
{/snippet}

{#snippet picker()}
	{#if welcome}
		<span class="pointer-events-none absolute left-2.5 text-muted-fg">
			{@render icon(
				library?.mediaType === 'show'
					? 'M4 4h16q2 0 2 2v10q0 2-2 2H4q-2 0-2-2V6q0-2 2-2Zm4 17h8'
					: 'M4 4h16q1 0 1 1v14q0 1-1 1H4q-1 0-1-1V5q0-1 1-1Zm4 0v16m8-16v16M3 9h5m8 0h5M3 15h5m8 0h5M8 12h8'
			)}
		</span>
	{/if}
	<LibraryPicker
		libraries={choices}
		value={libraryId}
		label="Chat about"
		detail={welcome && library && (wide || !choosing) ? librarySize(library) : ''}
		class={welcome
			? 'max-w-full bg-transparent pl-9 pr-2'
			: 'max-w-[35%] rounded-full bg-raised sm:max-w-48'}
		onpick={pickLibrary}
	/>
{/snippet}

{#snippet icon(d: string)}
	<svg
		aria-hidden="true"
		viewBox="0 0 24 24"
		class="size-5"
		fill="none"
		stroke="currentColor"
		stroke-width="2"
		stroke-linecap="round"
		stroke-linejoin="round"
	>
		<path {d} />
	</svg>
{/snippet}

<div
	class={showHistory
		? 'grid gap-6 md:grid-cols-[12rem_minmax(0,1fr)] lg:grid-cols-[15rem_minmax(0,1fr)] lg:gap-8'
		: ''}
>
	{#if showHistory}
		<aside
			class="hidden md:sticky md:top-20 md:block md:max-h-[calc(100dvh-6rem)] md:self-start md:overflow-y-auto"
		>
			{@render list()}
		</aside>
	{/if}

	<section
		aria-label="Chat"
		class="flex min-h-[calc(100dvh-12rem)] min-w-0 flex-col md:min-h-[calc(100dvh-7.5rem)]"
		{@attach welcome ? undefined : follow.watch}
	>
		{#if showHistory}
			<header
				class={welcome
					? '-mt-2 md:hidden'
					: '-mt-2 flex items-center gap-2 border-b pb-3 md:mt-0 md:gap-3'}
			>
				<button
					type="button"
					aria-label="Conversations"
					class="-ml-2 flex h-11 shrink-0 items-center gap-2 rounded-md px-3 text-sm hover:bg-raised md:hidden"
					onclick={() => (drawer = true)}
				>
					{@render icon('M4 7h16M4 12h16M4 17h10')}
					{#if welcome}Conversations{/if}
				</button>
				{#if !welcome}
					<div class="flex min-w-0 flex-1 flex-col gap-1 md:flex-row md:items-center md:gap-3">
						<h2 class="truncate font-display text-base font-semibold md:text-lg">{title}</h2>
						<p
							class="truncate text-xs text-muted-fg md:rounded-full md:border md:bg-surface md:px-2.5 md:py-1"
						>
							{library
								? libraryLine(library, libraryNames(libraries).get(library.id))
								: listed?.libraryTitle}
						</p>
					</div>
					{#if current && opened.seed}
						{@const seed = opened.seed}
						<a
							href={resolve(`libraries/${libraryId}/items/${seed.id}`)}
							aria-label={`Started from ${seed.title}`}
							class="flex max-w-[40%] shrink-0 items-center gap-2 rounded-md p-1 text-sm hover:bg-raised"
						>
							<Poster itemId={seed.id} title={seed.title} sizes="1.75rem" class="w-7 rounded-sm" />
							<span class="hidden truncate sm:inline">{seed.title}</span>
						</a>
					{:else if current && opened.seedOutput}
						{@const seed = opened.seedOutput}
						<a
							href={resolve(`collections/${seed.id}`)}
							aria-label={`Started from ${seed.title}`}
							class="max-w-[40%] shrink-0 truncate rounded-md p-1 text-sm hover:bg-raised"
						>
							{seed.title}
						</a>
					{/if}
					<a
						href={resolve('chat')}
						aria-label="New chat"
						class="-mr-2 flex size-11 shrink-0 items-center justify-center rounded-md hover:bg-raised md:hidden"
					>
						{@render icon('M12 5v14M5 12h14')}
					</a>
				{/if}
			</header>
		{/if}

		<div
			class={[
				'mx-auto flex w-full flex-col gap-4',
				welcome ? 'mt-auto max-w-3xl pb-5 sm:pb-6' : 'max-w-3xl flex-1 py-5'
			]}
		>
			{#if index && libraryId}<IndexNotice {libraryId} status={index} />{/if}
			{#if failure}<ErrorState message={failure} onretry={() => ((failure = ''), onready())} />{/if}

			{#if welcome}
				<Wizard class="mx-auto w-17 text-accent sm:w-20" />
				<h2 class="text-center text-2xl font-semibold tracking-tight text-balance sm:text-4xl">
					What would you like to watch?
				</h2>
			{:else if messages.length || turn || waiting.length}
				<MessageView
					{libraryId}
					{demoPrompts}
					onsuggest={text.trim() ? undefined : suggest}
					{messages}
					{drafts}
					{turn}
					queued={waiting}
					onunqueue={unqueue}
					{debug}
					trimmedThrough={context?.trimmedThrough}
					trimNote={context ? trimLine(context) : ''}
					library={library?.title ?? listed?.libraryTitle}
					mediaType={library?.mediaType}
					onstaged={(id, proposalId) =>
						(drafts = drafts.map((d) => (d.id === id ? { ...d, proposalId } : d)))}
				/>
			{:else}
				<EmptyState title={`Ask about ${library?.title ?? 'this library'}`}>
					Ask for {nouns(library?.mediaType).many} by mood, theme or people, and Mithrandir searches the
					library for you.
				</EmptyState>
			{/if}

			{#if turn?.error}<ErrorState message={`The reply failed: ${turn.error}`} />{/if}
			{#if sendError}<ErrorState message={sendError} />{/if}
		</div>

		<form
			onsubmit={send}
			class={[
				'@container/composer mx-auto w-full',
				welcome
					? 'mb-auto max-w-3xl pb-5'
					: 'sticky bottom-[calc(3.5rem+env(safe-area-inset-bottom))] z-10 max-w-3xl bg-bg pt-2 pb-2 md:bottom-0 md:pb-1'
			]}
		>
			<div
				class={[
					'composer relative gap-2',
					welcome
						? 'flex flex-wrap items-center p-2.5 sm:p-3'
						: choosing
							? 'flex flex-wrap items-end p-2 @2xl/composer:flex-nowrap'
							: 'flex items-end p-2'
				]}
			>
				{#if !welcome}{@render picker()}{/if}
				<MentionInput
					bind:this={mentionInput}
					bind:element={composer}
					bind:value={text}
					bind:mentions
					{welcome}
					{libraryId}
					library={library?.title}
					mediaType={library?.mediaType}
					onsubmit={send}
					class={welcome
						? choosing
							? 'basis-full pl-1.5 pr-12 @xl/composer:pr-1.5 sm:min-h-14 sm:text-lg'
							: 'basis-full px-1.5 sm:min-h-14 sm:text-lg'
						: choosing
							? 'order-first basis-full @2xl/composer:order-none @2xl/composer:basis-auto'
							: ''}
					placeholder={welcome
						? session.demo
							? 'Try a suggestion below…'
							: 'Ask about a mood, genre or actor…'
						: messages.length
							? 'Reply or refine…'
							: `Ask about ${library?.title ?? 'this library'}`}
				/>
				{#if welcome}
					<div class="relative mr-auto flex min-w-0 flex-1 items-center">
						<div
							class="relative flex min-w-0 items-center rounded-full bg-raised/75 has-[button]:hover:bg-raised"
						>
							{@render picker()}
						</div>
					</div>
					{#if !session.demo}
						<button
							type="button"
							class={[
								'flex h-11 min-w-10 items-center justify-center gap-1 rounded-md text-sm text-muted-fg hover:bg-raised hover:text-fg sm:px-2',
								choosing &&
									'@max-xl/composer:absolute @max-xl/composer:top-2 @max-xl/composer:right-2'
							]}
							aria-label="Mention a collection or playlist"
							title="Mention a collection or playlist"
							onclick={() => mentionInput.mention()}
						>
							<span class="text-lg font-medium">@</span><span class="hidden @xl/composer:inline">
								Mention
							</span>
						</button>
					{/if}
				{/if}
				<ChatModelPicker
					bind:models
					bind:saving={picking}
					{admin}
					onfailure={(m) => (sendError = m)}
					onpicked={() => void loadConversation()}
				/>
				{#if !welcome && context}
					<ContextGauge usage={context} {admin} mediaType={library?.mediaType} />
				{/if}
				<Button
					type="submit"
					size="icon"
					aria-label="Send"
					class="size-11 shrink-0 rounded-full"
					disabled={starting || picking || !text.trim() || !libraryId}
				>
					{@render icon('M12 19V5M5 12l7-7 7 7')}
				</Button>
			</div>
			{#if welcome}
				<ChatStarters
					mediaType={library?.mediaType}
					owner={!!library && ownedConnections.includes(library.connectionId)}
					{demoPrompts}
					onsuggest={suggest}
					disabled={starting}
				/>
				<LibraryInspiration
					{libraryId}
					mediaType={library?.mediaType}
					itemCount={library?.itemCount}
					{now}
					{demoPrompts}
					onsuggest={suggest}
					disabled={starting}
				/>
			{:else}
				<p
					class="mt-2 hidden px-1 text-xs text-muted-fg md:block [@media(max-height:650px)]:hidden"
				>
					Each chat talks to one library. Picking another library starts a new chat. Type @ to name
					one of its collections or playlists.
				</p>
			{/if}
		</form>
	</section>
</div>

<Sheet bind:open={drawer} title="Conversations">
	<!-- Picking a conversation or New chat closes the drawer. -->
	<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
	<div onclick={(e) => (e.target as Element).closest('a') && (drawer = false)}>
		{@render list()}
	</div>
</Sheet>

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
