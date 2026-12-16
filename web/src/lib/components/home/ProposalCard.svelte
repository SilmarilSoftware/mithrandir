<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '#lib/api/schema.js';
	import { proposalKind } from '#lib/home/home.ts';
	import { countOf } from '#lib/library/nouns.ts';
	import PosterStack from '../poster/PosterStack.svelte';
	import Button from '../ui/Button.svelte';

	type Proposal = components['schemas']['ProposalDetail'];

	// A staged proposal on Home: its posters, library, kind, film or show count,
	// title and why, with Approve and a link to the review page.
	let {
		proposal,
		library = '',
		busy = false,
		onapprove
	}: { proposal: Proposal; library?: string; busy?: boolean; onapprove: () => void } = $props();

	const eyebrow = $derived(
		[
			library,
			proposalKind(proposal.target, proposal.type, proposal.mediaType),
			countOf(proposal.itemCount, proposal.mediaType)
		]
			.filter(Boolean)
			.join(' · ')
	);

	const reason = $derived(proposal.why?.explanation || proposal.explanation);
</script>

<article aria-label={proposal.title} class="flex gap-5 rounded-[20px] border bg-surface p-5">
	<div class="shrink-0">
		<PosterStack items={proposal.items ?? []} max={3} />
	</div>
	<div class="flex min-w-0 flex-1 flex-col gap-2">
		<span class="text-xs tracking-widest text-muted-fg uppercase">
			{eyebrow}
		</span>
		<h3 class="text-xl font-semibold">{proposal.title}</h3>
		{#if reason}<p class="line-clamp-2 text-sm text-muted-fg">{reason}</p>{/if}
		<div class="mt-auto flex flex-wrap gap-2 pt-2">
			<Button onclick={onapprove} disabled={busy}>Approve</Button>
			<a
				href={resolve(`review/${proposal.id}`)}
				class="inline-flex h-9 items-center rounded-md bg-raised px-4 text-sm font-medium hover:bg-muted"
			>
				Look closer
			</a>
		</div>
	</div>
</article>
