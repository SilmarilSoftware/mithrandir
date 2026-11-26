<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '$lib/api/client';
	import ErrorState from '../shell/ErrorState.svelte';
	import Badge from '../ui/Badge.svelte';
	import Button from '../ui/Button.svelte';
	import { draftFields, stageError, type ChatDraft } from './draft';

	let { draft, onstaged }: { draft: ChatDraft; onstaged: (proposalId: string) => void } = $props();

	const f = $derived(draftFields(draft));
	const items = $derived(draft.items ?? []);
	const missing = $derived(Math.max(0, f.itemCount - items.length));
	let staging = $state(false);
	let error = $state('');

	async function stage() {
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
		if (data) onstaged(data.id);
		else error = stageError(response.status, f.target, problemDetail(problem, ''));
	}
</script>

<article
	aria-label={`Draft: ${f.title}`}
	class="flex w-full max-w-xl flex-col gap-3 rounded-lg border bg-surface p-4 shadow-xs"
>
	<header class="flex flex-wrap items-center gap-2">
		<h3 class="font-semibold">{f.title}</h3>
		{#if f.target}<Badge tone="accent">{f.target}</Badge>{/if}
		{#if f.type}<Badge>{f.type}</Badge>{/if}
	</header>
	{#if f.explanation}<p class="text-sm text-muted-fg">{f.explanation}</p>{/if}
	<ol aria-label="Items" class="max-h-60 overflow-y-auto text-sm">
		{#each items as item, i (i)}
			<li>
				{item.title}{#if item.year}<span class="text-muted-fg">{` (${item.year})`}</span>{/if}
			</li>
		{/each}
	</ol>
	{#if missing}
		<p class="text-sm text-muted-fg">
			{missing === 1 ? '1 item is' : `${missing} items are`} no longer in the library.
		</p>
	{/if}
	{#if error}<ErrorState message={error} />{/if}
	<footer class="flex items-center justify-end gap-3">
		{#if draft.proposalId}
			<span class="text-sm text-muted-fg">Staged</span>
			<a href={resolve(`/proposals/${draft.proposalId}`)} class="text-sm underline">
				Open in the review queue
			</a>
		{:else}
			<Button size="sm" onclick={stage} disabled={staging}>
				{staging ? 'Staging…' : 'Stage'}
			</Button>
		{/if}
	</footer>
</article>
