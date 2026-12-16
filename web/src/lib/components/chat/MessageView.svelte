<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import DraftCard from './DraftCard.svelte';
	import Markdown from './Markdown.svelte';
	import type { ChatDraft } from './draft';
	import { liveSteps } from './steps';
	import StepsLine from './StepsLine.svelte';
	import type { Turn } from './turn';
	import { splitMentions } from './mentions';
	import type { Queued } from './queue';
	import { groupTurns, type ChatTurn } from './turns';

	type Message = components['schemas']['ChatMessageJSON'];

	let {
		messages,
		drafts = [],
		turn,
		library = 'the library',
		mediaType,
		debug = false,
		queued = [],
		onunqueue = () => {},
		onstaged = () => {}
	}: {
		messages: Message[];
		drafts?: ChatDraft[];
		turn: Turn | null;
		/** The chat's library, for the words of each turn's line. */
		library?: string;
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
	} = $props();

	// One user message and Mithrandir's answer to it per turn; the answer's
	// tool calls fold into one line, then its words, then its drafts, so a
	// draft lands below the writeup that explains it, where the reader is.
	const turns = $derived(groupTurns(messages));
	const draftsOf = (t: ChatTurn) => drafts.filter((d) => t.messageIds.includes(d.messageId));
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
	const answered = (t: ChatTurn) =>
		t.steps.length > 0 || t.replies.length > 0 || draftsOf(t).length > 0;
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
	<DraftCard draft={d} {mediaType} onstaged={(p) => onstaged(d.id, p)} />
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
				class="max-w-[80%] self-end rounded-2xl rounded-br-sm bg-raised px-4 py-2.5 whitespace-pre-wrap"
			>
				{@render words(t.user.text)}
			</li>
		{/if}
		{#if answered(t) || debuggable(t)}
			<li aria-label="Mithrandir" class="flex min-w-0 flex-col gap-3">
				<StepsLine steps={t.steps} {library} {mediaType} />
				{#each t.replies as r (r.id)}
					<Markdown text={r.text} />
				{/each}
				{#each draftsOf(t) as d (d.id)}{@render draftCard(d)}{/each}
				{#if debuggable(t)}
					{@const id = t.user!.id}
					{@const snap = snapshots[id]}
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
	{/each}
	{#each orphans as d (d.id)}
		<li class="flex flex-col">{@render draftCard(d)}</li>
	{/each}
	{#if live}
		<li aria-label="Reply in progress" aria-busy={!live.done} class="flex flex-col gap-3">
			<StepsLine steps={liveSteps(live.tools)} {library} {mediaType} />
			{#if live.text}
				<Markdown text={live.text} />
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
					'max-w-[80%] rounded-2xl rounded-br-sm px-4 py-2.5 whitespace-pre-wrap',
					q.sending ? 'bg-raised' : 'border border-dashed text-muted-fg'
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
