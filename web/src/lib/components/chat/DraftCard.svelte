<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import Poster from '../poster/Poster.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import Button from '../ui/Button.svelte';
	import { countOf } from '#lib/library/nouns.ts';
	import { draftFields, draftKicker, stageError, type ChatDraft } from './draft';

	let {
		draft,
		mediaType,
		onstaged
	}: {
		draft: ChatDraft;
		/** The chat's library's media type, for its words: films or shows. */
		mediaType?: string;
		onstaged: (proposalId: string) => void;
	} = $props();

	const f = $derived(draftFields(draft));
	const items = $derived(draft.items ?? []);
	const missing = $derived(Math.max(0, f.itemCount - items.length));
	const about = $derived(
		[f.explanation, `${countOf(f.itemCount, mediaType)}.`].filter(Boolean).join(' ')
	);
	const caption = (item: { title: string; year?: number }) =>
		item.year ? `${item.title} (${item.year})` : item.title;
	let staging = $state(false);
	let error = $state('');

	// Send to review stages the draft as a proposal. Edit does the same and
	// opens it in Review, where its title, description and items are edited.
	async function stage(open: boolean) {
		staging = true;
		error = '';
		const {
			data,
			error: problem,
			response
		} = await api.POST('/api/v1/chat-drafts/{id}/stage', {
			params: { path: { id: draft.id } }
		});
		staging = false;
		if (!data) {
			error = stageError(response.status, f.target, problemDetail(problem, ''));
			return;
		}
		onstaged(data.id);
		if (open) void goto(resolve(`review/${data.id}`));
	}
</script>

<article
	aria-label={`Draft: ${f.title}`}
	class={[
		'flex w-full flex-col gap-4 rounded-2xl border bg-surface p-4 sm:p-5',
		draft.replaced && !draft.proposalId && 'opacity-60'
	]}
>
	<header class="flex flex-wrap items-start justify-between gap-3">
		<div class="flex min-w-0 flex-col gap-1">
			<span class="text-xs font-medium tracking-wider text-accent uppercase">
				{draftKicker(f)}
			</span>
			<h3 class="font-display text-xl font-semibold">{f.title}</h3>
			<p class="text-sm text-muted-fg">{about}</p>
		</div>
		<div class="flex w-full gap-2 sm:w-auto">
			{#if draft.proposalId}
				<span class="text-sm text-muted-fg">In review</span>
				<a href={resolve(`review/${draft.proposalId}`)} class="text-sm underline">
					Open in Review
				</a>
			{:else if draft.replaced}
				<span class="text-sm text-muted-fg">Replaced by a newer version below</span>
			{:else}
				<Button
					variant="secondary"
					class="h-11 flex-1 sm:h-9 sm:flex-none"
					onclick={() => stage(true)}
					disabled={staging}
				>
					Edit
				</Button>
				<Button
					class="h-11 flex-[2] sm:h-9 sm:flex-none"
					onclick={() => stage(false)}
					disabled={staging}
				>
					{staging ? 'Sending…' : 'Send to review'}
				</Button>
			{/if}
		</div>
	</header>
	<ul
		aria-label="Items"
		class="grid grid-cols-[repeat(auto-fill,minmax(4.5rem,1fr))] gap-3 sm:grid-cols-[repeat(auto-fill,minmax(5.5rem,1fr))]"
	>
		{#each items as item (item.id)}
			<li class="flex min-w-0 flex-col gap-1.5">
				<Poster itemId={item.id} title={item.title} sizes="6rem" />
				<span class="text-xs text-muted-fg">{caption(item)}</span>
			</li>
		{/each}
	</ul>
	{#if missing}
		<p class="text-sm text-muted-fg">
			{countOf(missing, mediaType)}
			{missing === 1 ? 'is' : 'are'} no longer in the library.
		</p>
	{/if}
	{#if draft.proposalDeleted && !draft.proposalId}
		<p class="text-sm text-muted-fg">
			Its proposal was deleted from Review. You can send it again.
		</p>
	{/if}
	{#if error}<ErrorState message={error} />{/if}
</article>
