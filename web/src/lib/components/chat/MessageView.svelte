<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '$lib/api/schema';
	import { session } from '$lib/session.svelte';
	import DraftCard from './DraftCard.svelte';
	import type { ChatDraft } from './draft';
	import { liveSteps } from './steps';
	import StepsLine from './StepsLine.svelte';
	import type { Turn } from './turn';
	import { groupTurns, type ChatTurn } from './turns';

	type Message = components['schemas']['ChatMessageJSON'];

	let {
		messages,
		drafts = [],
		turn,
		library = 'the library',
		onstaged = () => {}
	}: {
		messages: Message[];
		drafts?: ChatDraft[];
		turn: Turn | null;
		/** The chat's library, for the words of each turn's line. */
		library?: string;
		onstaged?: (draftId: string, proposalId: string) => void;
	} = $props();

	// One user message and Mithrandir's answer to it per turn; the answer's
	// tool calls fold into one line, then its drafts, then its words.
	const turns = $derived(groupTurns(messages));
	const draftsOf = (t: ChatTurn) => drafts.filter((d) => t.messageIds.includes(d.messageId));
	// A draft whose message is not loaded goes last.
	const orphans = $derived(drafts.filter((d) => !messages.some((m) => m.id === d.messageId)));
	const live = $derived(turn && !turn.done ? turn : null);
	// Admins can open what each turn sent to the model, from the answer.
	const admin = $derived(session.user?.role === 'admin');
	const debuggable = (t: ChatTurn) => admin && t.user !== null && t.user.id !== live?.messageId;
	const answered = (t: ChatTurn) =>
		t.steps.length > 0 || t.replies.length > 0 || draftsOf(t).length > 0;
</script>

{#snippet draftCard(d: ChatDraft)}
	<DraftCard draft={d} onstaged={(p) => onstaged(d.id, p)} />
{/snippet}

<ol aria-label="Messages" class="flex flex-col gap-6">
	{#each turns as t, i (t.user?.id ?? i)}
		{#if t.user}
			<li
				aria-label="You"
				class="max-w-[80%] self-end rounded-2xl rounded-br-sm bg-raised px-4 py-2.5 whitespace-pre-wrap"
			>
				{t.user.text}
			</li>
		{/if}
		{#if answered(t) || debuggable(t)}
			<li aria-label="Mithrandir" class="flex min-w-0 flex-col gap-3">
				<StepsLine steps={t.steps} {library} />
				{#each draftsOf(t) as d (d.id)}{@render draftCard(d)}{/each}
				{#each t.replies as r (r.id)}
					<p class="leading-relaxed whitespace-pre-wrap">{r.text}</p>
				{/each}
				{#if debuggable(t)}
					<a
						href={resolve(`/settings/debug/turns/${t.user!.id}`)}
						class="self-start text-xs text-muted-fg underline hover:text-fg"
					>
						Debug this turn
					</a>
				{/if}
			</li>
		{/if}
	{/each}
	{#each orphans as d (d.id)}
		<li class="flex flex-col">{@render draftCard(d)}</li>
	{/each}
	{#if live}
		<li aria-label="Reply in progress" aria-busy="true" class="flex flex-col gap-3">
			<StepsLine steps={liveSteps(live.tools)} {library} />
			{#if live.text}
				<p class="leading-relaxed whitespace-pre-wrap">{live.text}</p>
			{:else}
				<p class="text-sm text-muted-fg">Thinking…</p>
			{/if}
		</li>
	{/if}
</ol>
