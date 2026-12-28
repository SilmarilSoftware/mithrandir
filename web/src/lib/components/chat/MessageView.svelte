<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import { capitalized, nouns } from '#lib/library/nouns.ts';
	import Poster from '../poster/Poster.svelte';
	import DraftCard from './DraftCard.svelte';
	import Markdown from './Markdown.svelte';
	import type { ChatDraft } from './draft';
	import { liveSteps } from './steps';
	import StepsLine from './StepsLine.svelte';
	import type { Turn } from './turn';
	import { plainMentions, splitMentions } from './mentions';
	import type { Queued } from './queue';
	import { groupTurns, type ChatTurn } from './turns';

	type Message = components['schemas']['ChatMessageJSON'];

	let {
		messages,
		drafts = [],
		turn,
		library = 'the library',
		libraryId,
		onsuggest,
		demoPrompts,
		mediaType,
		debug = false,
		queued = [],
		onunqueue = () => {},
		onstaged = () => {},
		trimmedThrough,
		trimNote = ''
	}: {
		messages: Message[];
		drafts?: ChatDraft[];
		turn: Turn | null;
		/** The chat's library, for the words of each turn's line. */
		library?: string;
		/** The library whose item pages the posters open. */
		libraryId?: string;
		/** Puts a follow-up in the composer for editing. */
		onsuggest?: (prompt: string) => void;
		/** In the public demo, the only questions it can answer. */
		demoPrompts?: string[];
		/** The library's media type, for its words: films or shows. */
		mediaType?: string;
		/**
		 * Whether each finished turn offers Debug, which saves a snapshot of
		 * what the chat sent the model so far. Only for an admin who turned it
		 * on in Settings › Debug.
		 */
		debug?: boolean;
		/** Messages that wait for the running reply to finish, or that were refused. */
		queued?: Queued[];
		/** Takes a waiting message back into the composer to edit, or drops it. */
		onunqueue?: (id: number, edit: boolean) => void;
		onstaged?: (draftId: string, proposalId: string) => void;
		/**
		 * The user message whose turn is the newest to give up detail to make
		 * room in the model's window; trimNote, a quiet line, follows it.
		 */
		trimmedThrough?: string;
		trimNote?: string;
	} = $props();

	// One user message and Mithrandir's answer to it per turn; the answer's
	// tool calls fold into one line, then its words, then its drafts, so a
	// draft lands below the writeup that explains it, where the reader is.
	const turns = $derived.by(() => {
		const found = new Map(messages.filter((m) => m.role === 'tool').map((m) => [m.id, m.results]));
		return groupTurns(messages).map((t) => {
			const cards = drafts.filter((d) => t.messageIds.includes(d.messageId));
			const finished = t.replies.some((r) => !r.toolCalls?.length);
			// Search and inspection can find the same title. Where there's a
			// draft, its own posters take the place of search results.
			const items =
				finished && !cards.length ? t.messageIds.flatMap((id) => found.get(id) ?? []) : [];
			const unique = new Map(items.map((item) => [item.id, item]));
			return { ...t, cards, finished, matches: [...unique.values()].slice(0, 6) };
		});
	});
	const kind = $derived(nouns(mediaType));

	const followUps = $derived.by(() => {
		const latest = turns.at(-1);
		if (!onsuggest || turn || queued.length || !latest?.user || !latest.finished) return [];
		if (demoPrompts) {
			return demoPrompts
				.filter((p) => p !== latest.user?.text)
				.slice(0, 2)
				.map((prompt) => ({ label: plainMentions(prompt), prompt }));
		}

		const pick = {
			label: 'Pick one for tonight',
			prompt: `Which ${kind.one} would you pick for tonight, and why?`
		};
		const more = {
			label: `Find similar ${kind.many}`,
			prompt: `Find more ${kind.many} like these in my library.`
		};
		const draft = latest.cards.findLast((d) => !d.replaced);
		if (draft) {
			const narrow = !draft.proposalId && (draft.items?.length ?? 0) > 3;
			return [
				more,
				narrow
					? {
							label: 'Narrow it down',
							prompt: 'Revise this draft to keep only the three strongest matches.'
						}
					: pick
			];
		}
		if (latest.matches.length > 1) {
			return [
				pick,
				{ label: 'Make a playlist', prompt: `Draft a playlist from these ${kind.many}.` }
			];
		}
		if (latest.matches.length)
			return [
				more,
				{ label: 'Tell me more', prompt: 'Tell me more about this one without spoilers.' }
			];
		return [
			pick,
			{ label: 'Surprise me', prompt: `Surprise me with three ${kind.many} from my library.` }
		];
	});
	// A draft whose message is not loaded goes last.
	const orphans = $derived(drafts.filter((d) => !messages.some((m) => m.id === d.messageId)));
	// A finished reply stays as it streamed until the saved one replaces it,
	// so its words never blink out while the conversation reloads. A failed
	// reply shows its error instead.
	const live = $derived(turn && !turn.error ? turn : null);
	const debuggable = (t: ChatTurn) => debug && t.user !== null && t.user.id !== live?.messageId;
	// Per turn, by its user message: saving, the saved snapshot's ID, or why
	// saving failed.
	let snapshots = $state<Record<string, { busy?: boolean; id?: string; failure?: string }>>({});

	async function snapshot(messageId: string) {
		snapshots[messageId] = { busy: true };
		const { data, error } = await api.POST('/api/v1/admin/chat-debug/snapshots', {
			body: { messageId }
		});
		snapshots[messageId] = data
			? { id: data.id }
			: { failure: problemDetail(error, 'Could not save a debug snapshot.') };
	}
	// A message sent to another chat model than the person's message before
	// it starts with a quiet line naming the new model. Older messages carry
	// no model and never make one.
	const switches = $derived.by(() => {
		const at: Record<string, string> = {};
		let last = '';
		for (const m of messages) {
			if (m.role !== 'user' || !m.chatModel) continue;
			if (last && m.chatModel !== last) at[m.id] = m.chatModel;
			last = m.chatModel;
		}
		return at;
	});
</script>

{#snippet words(text: string)}
	{#each splitMentions(text) as part, j (j)}{#if 'mention' in part}<a
				href={resolve(`collections/${part.mention.id}`)}
				class="rounded-sm font-medium text-accent underline-offset-2 hover:underline"
			>
				@{part.mention.title}
			</a>{:else}{part.text}{/if}{/each}
{/snippet}

{#snippet draftCard(d: ChatDraft)}
	<DraftCard draft={d} {libraryId} {mediaType} onstaged={(p) => onstaged(d.id, p)} />
{/snippet}

<ol aria-label="Messages" class="flex flex-col gap-6">
	{#each turns as t, i (t.user?.id ?? i)}
		{#if t.user && switches[t.user.id]}
			<li class="flex items-center gap-3 text-xs text-muted-fg">
				<span aria-hidden="true" class="h-px flex-1 bg-border"></span>
				Switched to {switches[t.user.id]}
				<span aria-hidden="true" class="h-px flex-1 bg-border"></span>
			</li>
		{/if}
		{#if t.user}
			<li
				aria-label="You"
				class="max-w-[85%] self-end rounded-lg rounded-br-sm bg-accent/10 px-4 py-2.5 wrap-anywhere whitespace-pre-wrap"
			>
				{@render words(t.user.text)}
			</li>
		{/if}
		{#if t.steps.length || t.replies.length || t.cards.length || debuggable(t)}
			<li aria-label="Mithrandir" class="@container flex min-w-0 flex-col gap-3 wrap-anywhere">
				<StepsLine steps={t.steps} {library} {mediaType} />
				{#each t.replies as r (r.id)}
					<Markdown text={r.text} class="border-l-2 border-accent/50 pl-3.5" />
				{/each}
				{#if libraryId && t.matches.length}
					{const heading = $derived(`${capitalized(kind.many)} found in ${library}`)}
					<h3 class="flex items-center gap-3 font-sans text-sm font-medium text-muted-fg">
						{heading}
						<span class="h-px flex-1 bg-border"></span>
					</h3>
					<ul
						aria-label={heading}
						class="grid grid-cols-3 gap-x-2 gap-y-3 @lg:grid-cols-6 @lg:gap-x-3"
					>
						{#each t.matches as item (item.id)}
							{const caption = $derived(item.year ? `${item.title} (${item.year})` : item.title)}
							<li class="min-w-0">
								<a
									href={resolve(`libraries/${libraryId}/items/${item.id}`)}
									class="group flex flex-col gap-1.5 rounded-md text-sm font-medium hover:text-accent"
									title={caption}
									aria-label={caption}
								>
									<Poster
										itemId={item.id}
										title={item.title}
										sizes="7rem"
										class="rounded-sm shadow-sm group-hover:ring-2 group-hover:ring-accent"
									/>
									<span class="line-clamp-2 text-pretty">{item.title}</span>
									{#if item.year}<span class="-mt-1 text-xs text-muted-fg">{item.year}</span>{/if}
								</a>
							</li>
						{/each}
					</ul>
				{/if}
				{#each t.cards as d (d.id)}{@render draftCard(d)}{/each}
				{#if debuggable(t)}
					{const id = $derived(t.user!.id)}
					{const snap = $derived(snapshots[id])}
					<p class="flex flex-wrap items-center gap-2 text-xs text-muted-fg">
						{#if snap?.id}
							<span role="status">Debug snapshot saved.</span>
							<a
								href={resolve(`settings/debug/snapshots/${snap.id}`)}
								class="underline hover:text-fg"
							>
								Open it
							</a>
						{:else}
							<button
								type="button"
								class="underline hover:text-fg disabled:no-underline"
								disabled={snap?.busy}
								onclick={() => snapshot(id)}
							>
								{snap?.busy ? 'Saving…' : 'Debug'}
							</button>
							{#if snap?.failure}<span role="alert" class="text-danger">{snap.failure}</span>{/if}
						{/if}
					</p>
				{/if}
			</li>
		{/if}
		{#if trimNote && t.user && t.user.id === trimmedThrough}
			<li class="flex items-center gap-3 text-center text-xs text-muted-fg">
				<span aria-hidden="true" class="h-px flex-1 bg-border"></span>
				{trimNote}
				<span aria-hidden="true" class="h-px flex-1 bg-border"></span>
			</li>
		{/if}
	{/each}
	{#each orphans as d (d.id)}
		<li class="flex flex-col">{@render draftCard(d)}</li>
	{/each}
	{#if live}
		<li aria-label="Reply in progress" aria-busy={!live.done} class="flex flex-col gap-3">
			<StepsLine steps={liveSteps(live.tools)} {library} {mediaType} />
			{#if live.text}
				<Markdown text={live.text} class="border-l-2 border-accent/50 pl-3.5" />
			{:else}
				<p class="text-sm text-muted-fg">Thinking…</p>
			{/if}
		</li>
	{/if}
	<!-- A message on its way looks sent. One that waits for the reply to
	     finish, or that was refused, is outlined and says so. -->
	{#each queued as q (q.id)}
		<li aria-label={q.sending ? 'You' : 'Not sent yet'} class="flex flex-col items-end gap-1.5">
			<p
				class={[
					'max-w-[85%] rounded-lg rounded-br-sm px-4 py-2.5 wrap-anywhere whitespace-pre-wrap',
					q.sending ? 'bg-accent/10' : 'border border-dashed text-muted-fg'
				]}
			>
				{@render words(q.text)}
			</p>
			{#if !q.sending}
				<p class="flex flex-wrap items-center justify-end gap-x-3 gap-y-1 text-xs text-muted-fg">
					{#if q.error !== undefined}
						<span role="alert" class="text-danger">Not sent{q.error ? `: ${q.error}` : ''}</span>
					{:else}
						<span>Waiting for the reply to finish</span>
					{/if}
					<button
						type="button"
						class="underline hover:text-fg"
						onclick={() => onunqueue(q.id, true)}
					>
						Edit
					</button>
					<button
						type="button"
						class="underline hover:text-fg"
						onclick={() => onunqueue(q.id, false)}
					>
						Remove
					</button>
				</p>
			{/if}
		</li>
	{/each}
</ol>

{#if followUps.length}
	<div role="group" aria-label="Follow-up questions" class="flex flex-wrap items-center gap-2">
		{#if demoPrompts}
			<span class="basis-full text-xs font-medium text-muted-fg lg:basis-auto">
				Ask in a new chat
			</span>
		{/if}
		{#each followUps as { label, prompt } (prompt)}
			<button
				type="button"
				class="suggestion min-h-10 min-w-0 gap-1.5 text-left wrap-anywhere hover:text-fg sm:min-h-8 sm:px-3 sm:py-1"
				onclick={() => onsuggest?.(prompt)}
				title={plainMentions(prompt)}
			>
				<svg
					aria-hidden="true"
					class="size-4 shrink-0 text-accent"
					viewBox="0 0 24 24"
					fill="none"
					stroke="currentColor"
					stroke-width="1.8"
					stroke-linecap="round"
					stroke-linejoin="round"
				>
					<path d="M4 5v6a4 4 0 0 0 4 4h12m-5-5 5 5-5 5" />
				</svg>
				{label}
			</button>
		{/each}
	</div>
{/if}
