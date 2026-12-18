<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '#lib/api/schema.js';
	import { proposalKind } from '#lib/home/home.ts';
	import { countOf } from '#lib/library/nouns.ts';
	import PosterStack from '../poster/PosterStack.svelte';
	import AdditionTag from '../proposals/AdditionTag.svelte';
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

<article
	aria-label={proposal.title}
	class="@container relative isolate flex flex-col rounded-lg border bg-surface shadow-xs transition-colors hover:border-muted-fg/60"
>
	<div
		class="grid flex-1 grid-cols-[auto_minmax(0,1fr)] items-center gap-x-4 gap-y-3 p-4 @md:gap-x-6 @md:p-5"
	>
		<div class="isolate @md:row-span-2 @lg:scale-110">
			<PosterStack items={proposal.items ?? []} max={3} total={proposal.itemCount} />
		</div>
		<div class="flex min-w-0 flex-col items-start gap-1.5">
			{#if proposal.outputId}<AdditionTag title={proposal.outputTitle} />{/if}
			<span class="text-xs font-medium text-balance wrap-anywhere text-muted-fg">{eyebrow}</span>
			<h3 class="text-xl leading-tight font-semibold tracking-tight wrap-anywhere @md:text-2xl">
				{proposal.title}
			</h3>
			{#if reason}<p class="line-clamp-2 text-sm wrap-anywhere text-muted-fg">{reason}</p>{/if}
		</div>
		<div
			class="col-span-full mt-auto flex flex-wrap items-center justify-between gap-1 @md:col-span-1 @md:justify-start @md:gap-3"
		>
			<a
				href={resolve(`review/${proposal.id}`)}
				class="inline-flex h-10 items-center gap-2 rounded-md bg-accent/10 px-3.5 text-sm font-semibold after:absolute after:inset-0 after:rounded-lg hover:bg-accent hover:text-accent-fg focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:outline-offset-2 focus-visible:after:outline-ring"
			>
				Look closer <span aria-hidden="true">→</span>
			</a>
			<Button
				class="relative z-10 h-10 px-2 text-muted-fg hover:text-fg disabled:pointer-events-auto"
				variant="ghost"
				onclick={onapprove}
				disabled={busy}
			>
				Approve for later
			</Button>
		</div>
	</div>
</article>
