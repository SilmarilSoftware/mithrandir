<script lang="ts">
	import type { ApplyTracker } from '$lib/proposals/apply.svelte';
	import type { ProposalDetail } from '$lib/proposals/states';
	import Button from '../ui/Button.svelte';
	import { buttonVariants } from '../ui/button';
	import Card from '../ui/Card.svelte';
	import Dialog from '../ui/Dialog.svelte';

	let {
		proposal,
		apply,
		disabled = false
	}: { proposal: ProposalDetail; apply: ApplyTracker; disabled?: boolean } = $props();

	let confirming = $state(false);
	const job = $derived(apply.job);
	const canApply = $derived(proposal.target === 'collection' && proposal.state === 'approved');
	// Only the server owner sees collection proposals, so no role check here.
	const shown = $derived(
		proposal.target === 'collection' &&
			(apply.active || (proposal.state !== 'staged' && proposal.state !== 'rejected'))
	);

	function confirm() {
		confirming = false;
		void apply.start();
	}
</script>

{#if shown}
	<Card title="Plex">
		{#if apply.active}
			<div class="flex flex-col gap-2" role="status" aria-label="Apply progress">
				<p class="text-sm">
					{job?.status === 'running' ? 'Creating the collection in Plex…' : 'Waiting to apply…'}
				</p>
				{#if job && job.progressTotal > 0}
					<progress
						class="w-full"
						max={job.progressTotal}
						value={job.progressDone}
						aria-label="Apply progress"
					></progress>
				{/if}
			</div>
		{:else if proposal.state === 'applied'}
			<div class="flex flex-wrap items-center justify-between gap-3">
				<p class="text-sm text-success">This collection is in Plex.</p>
				{#if proposal.plexUrl}
					<!-- eslint-disable svelte/no-navigation-without-resolve -- Plex Web, not an app route -->
					<a
						class={buttonVariants({ variant: 'outline' })}
						href={proposal.plexUrl}
						target="_blank"
						rel="noopener noreferrer"
					>
						Open in Plex
					</a>
					<!-- eslint-enable svelte/no-navigation-without-resolve -->
				{/if}
			</div>
		{:else if proposal.state === 'apply_uncertain'}
			<p class="text-sm text-danger" role="alert">
				Plex did not confirm the write, so the collection may or may not exist. Check Plex before
				trying again.{apply.error ? ` (${apply.error})` : ''}
			</p>
		{:else if canApply}
			{#if apply.outcome === 'failed'}
				<p class="text-sm text-danger" role="alert">
					The apply failed{apply.error ? `: ${apply.error}` : '.'} Nothing was written to Plex.
				</p>
			{/if}
			<div class="flex flex-wrap items-center justify-between gap-3">
				<p class="text-sm text-muted-fg">
					Create this as a collection of {proposal.itemCount} titles in Plex.
				</p>
				<Button {disabled} onclick={() => (confirming = true)}>Apply to Plex</Button>
			</div>
		{/if}
	</Card>

	<Dialog
		bind:open={confirming}
		title="Apply to Plex?"
		description={`This creates the collection “${proposal.title}” with ${proposal.itemCount} titles in Plex.`}
	>
		{#snippet footer()}
			<Button variant="ghost" onclick={() => (confirming = false)}>Cancel</Button>
			<Button {disabled} onclick={confirm}>Apply</Button>
		{/snippet}
	</Dialog>
{/if}
