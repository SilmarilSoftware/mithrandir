<script lang="ts">
	import { openInPlex } from '#lib/demo.svelte.ts';
	import { capitalized, countOf, nouns } from '#lib/library/nouns.ts';
	import type { ApplyTracker } from '#lib/proposals/apply.svelte.ts';
	import type { ProposalEditor } from '#lib/proposals/editor.svelte.ts';
	import Button from '../ui/Button.svelte';
	import { buttonVariants } from '../ui/button';
	import Dialog from '../ui/Dialog.svelte';

	// The sticky bar under a proposal: the decision for one still in review,
	// the apply job's progress while it runs, and the outcome once it ends.
	// A rejected proposal can be deleted for good; ondelete hears it went.
	let {
		editor,
		apply,
		disabled = false,
		ondelete
	}: {
		editor: ProposalEditor;
		apply: ApplyTracker;
		disabled?: boolean;
		ondelete?: (id: string) => void;
	} = $props();

	let confirming = $state(false);
	let deleting = $state(false);
	const p = $derived(editor.proposal);
	const job = $derived(apply.job);
	const addable = $derived(p.state === 'staged' || p.state === 'approved');
	// A collection is the server's, for everyone with the library; a playlist
	// is made in the person's own Plex account.
	const kind = $derived(p.target === 'playlist' ? 'playlist' : 'collection');
	const words = $derived(nouns(p.mediaType));
	const films = $derived(countOf(p.itemCount, p.mediaType));
	// An addition to a collection Mithrandir already manages, by its title.
	const addsTo = $derived(p.outputId ? p.outputTitle || 'the collection' : '');

	function confirm() {
		confirming = false;
		void apply.start();
	}

	async function remove() {
		deleting = false;
		const id = p.id;
		if (await editor.delete()) ondelete?.(id);
	}
</script>

<div
	class="sticky bottom-[calc(3.5rem+env(safe-area-inset-bottom))] z-10 -mx-4 flex flex-col gap-3 border-t bg-surface px-4 py-3 md:bottom-4 md:mx-0 md:rounded-lg md:border md:px-5 md:py-4 md:shadow-lg"
>
	{#if apply.active}
		<div class="flex flex-col gap-2" role="status" aria-label="Apply progress">
			<p class="text-sm">
				{#if job?.status !== 'running'}
					Waiting to add it to Plex…
				{:else if addsTo}
					Adding the {words.many} to {addsTo} in Plex…
				{:else}
					Adding the {kind} to Plex…
				{/if}
			</p>
			{#if job && job.progressTotal > 0}
				<progress
					class="w-full accent-accent"
					max={job.progressTotal}
					value={job.progressDone}
					aria-label="Apply progress"
				></progress>
			{/if}
		</div>
	{:else if p.state === 'applied'}
		<div class="flex flex-wrap items-center justify-between gap-3">
			<p class="text-sm text-success">
				{addsTo ? `These ${words.many} are in ${addsTo} in Plex.` : `This ${kind} is in Plex.`}
			</p>
			{#if p.plexUrl}
				<!-- eslint-disable svelte/no-navigation-without-resolve -- Plex Web, not an app route -->
				<a
					class={buttonVariants({ variant: 'secondary' })}
					href={p.plexUrl}
					target="_blank"
					onclick={openInPlex}
					rel="noopener noreferrer"
				>
					Open in Plex
				</a>
				<!-- eslint-enable svelte/no-navigation-without-resolve -->
			{/if}
		</div>
	{:else if p.state === 'apply_uncertain'}
		<p class="text-sm text-danger" role="alert">
			Plex did not confirm the write, so the {kind} may or may not exist. Check Plex before trying again.{apply.error
				? ` (${apply.error})`
				: ''}
		</p>
	{:else}
		{#if apply.outcome === 'failed'}
			<p class="text-sm text-danger" role="alert">
				Adding it to Plex failed{apply.error ? `: ${apply.error}` : '.'}
				{addsTo
					? `Plex may already have some of the ${words.many}; adding again adds only the ones ${addsTo} lacks.`
					: 'Nothing was written to Plex.'}
			</p>
		{/if}
		<div class="flex flex-col gap-2 md:flex-row md:flex-wrap md:items-center">
			<p class="text-center text-sm text-balance text-muted-fg md:min-w-60 md:flex-1 md:text-left">
				{#if p.state === 'approved'}Approved for later.{:else if p.state === 'rejected'}Rejected.{/if}
				Nothing changes in Plex until you add it.
			</p>
			<div
				class="flex gap-2 max-md:*:h-auto max-md:*:min-h-11 max-md:*:flex-auto max-md:*:px-2 max-md:*:text-balance max-md:*:whitespace-normal md:ml-auto"
			>
				{#if p.state === 'rejected'}
					<Button
						variant="ghost"
						class="text-danger underline"
						{disabled}
						onclick={() => (deleting = true)}
					>
						Delete
					</Button>
					<Button variant="secondary" {disabled} onclick={() => editor.setState('staged')}>
						Move back to Waiting
					</Button>
				{:else}
					<Button
						variant="ghost"
						class="text-muted-fg underline"
						{disabled}
						onclick={() => editor.setState('rejected')}
					>
						Reject
					</Button>
					{#if p.state === 'staged'}
						<Button variant="secondary" {disabled} onclick={() => editor.setState('approved')}>
							Approve for later
						</Button>
					{:else}
						<Button variant="secondary" {disabled} onclick={() => editor.setState('staged')}>
							Move back to Waiting
						</Button>
					{/if}
					{#if addable}
						<Button {disabled} onclick={() => (confirming = true)}>
							{addsTo ? 'Add to collection' : 'Add to Plex'}
						</Button>
					{/if}
				{/if}
			</div>
		</div>
	{/if}
</div>

<Dialog
	bind:open={confirming}
	title="Add to Plex?"
	description={addsTo
		? `This adds ${films} to the collection “${addsTo}” in Plex. ${capitalized(words.many)} it already holds stay as they are.`
		: kind === 'playlist'
			? `This creates your playlist “${p.title}” with ${films} in your Plex account.`
			: `This creates the collection “${p.title}” with ${films} in Plex.`}
>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (confirming = false)}>Cancel</Button>
		<Button {disabled} onclick={confirm}>Add it</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={deleting}
	title="Delete proposal?"
	description={`Delete “${p.title}”? It goes away for good. Nothing in Plex changes.`}
>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (deleting = false)}>Cancel</Button>
		<Button variant="danger" {disabled} onclick={remove}>Delete</Button>
	{/snippet}
</Dialog>
