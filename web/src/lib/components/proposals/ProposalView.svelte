<script lang="ts">
	import { onDestroy, untrack } from 'svelte';
	import { ApplyTracker } from '#lib/proposals/apply.svelte.ts';
	import { ProposalEditor } from '#lib/proposals/editor.svelte.ts';
	import { kindLabel, type ProposalDetail } from '#lib/proposals/states.ts';
	import { countOf, nouns } from '#lib/library/nouns.ts';
	import { whyLines } from '#lib/proposals/why.ts';
	import RelativeTime from '../poster/RelativeTime.svelte';
	import Dialog from '../ui/Dialog.svelte';
	import InlineEdit from '../ui/InlineEdit.svelte';
	import AdditionTarget from './AdditionTarget.svelte';
	import ItemGrid from './ItemGrid.svelte';
	import ItemSearch from './ItemSearch.svelte';
	import ReviewBar from './ReviewBar.svelte';
	import StateBadge from './StateBadge.svelte';

	// The Review page's right pane: one proposal, edited in place, with the
	// decision bar under it. onchange hears every new copy of the proposal,
	// so the queue beside it can follow.
	// ondelete hears that a rejected proposal was deleted.
	let {
		proposal,
		onchange,
		ondelete
	}: {
		proposal: ProposalDetail;
		onchange?: (p: ProposalDetail) => void;
		ondelete?: (id: string) => void;
	} = $props();

	// svelte-ignore state_referenced_locally
	const editor = new ProposalEditor(proposal);
	const apply = new ApplyTracker(editor);
	onDestroy(() => apply.close());
	const p = $derived(editor.proposal);
	const busy = $derived(editor.busy || apply.active);
	const ids = $derived(editor.items.map((i) => i.id));
	const target = $derived(p.target === 'collection' ? 'Collection' : 'Playlist');
	const source = $derived(p.why.source === 'chat' ? 'chat' : 'auto-categorize');
	// A proposal that adds films to a collection Mithrandir already manages:
	// its title is only a label, since applying keeps the collection's name.
	const addsTo = $derived(p.outputId ? p.outputTitle || 'a collection' : '');
	const one = $derived(nouns(p.mediaType).one);
	let adding = $state(false);

	// Only a new copy of the proposal runs this again: whatever state the
	// handler reads (the queue's rows, which it then writes) stays out of it,
	// or the write would call the handler again without end.
	let first = true;
	$effect(() => {
		const current = editor.proposal;
		if (first) first = false;
		else untrack(() => onchange?.(current));
	});
</script>

<article class="flex flex-col gap-7">
	<header class="flex flex-col gap-2">
		<p class="flex flex-wrap items-center gap-2 text-xs tracking-wider text-muted-fg uppercase">
			<span>
				{#if p.outputId}
					<svg
						viewBox="0 0 24 24"
						class="-mt-0.5 mr-1 inline size-3.5 text-accent"
						aria-hidden="true"
					>
						<path
							d="M12 5v14M5 12h14"
							stroke="currentColor"
							stroke-width="3"
							stroke-linecap="round"
						/>
					</svg>Adds to an existing collection
				{:else}
					New {target.toLowerCase()} · {kindLabel(p.type, p.mediaType)}
				{/if}
				· suggested by {source}
				<RelativeTime at={p.createdAt} />
			</span>
			{#if p.state !== 'staged'}<StateBadge state={p.state} />{/if}
		</p>
		{#if p.editable && !addsTo}
			<h2>
				<InlineEdit
					label="Title"
					value={p.title}
					required
					maxlength={200}
					disabled={busy}
					onsave={(t) => editor.rename(t)}
					class="font-display text-3xl font-bold tracking-tight md:text-4xl"
				/>
			</h2>
			<InlineEdit
				label="Description"
				value={p.explanation}
				maxlength={1000}
				placeholder="Add a description"
				disabled={busy}
				onsave={(d) => editor.describe(d)}
				class="text-base text-muted-fg"
			/>
		{:else if p.editable}
			<h2 class="font-display text-3xl font-bold tracking-tight md:text-4xl">{p.title}</h2>
			<InlineEdit
				label="Description"
				value={p.explanation}
				maxlength={1000}
				placeholder="Add a description"
				disabled={busy}
				onsave={(d) => editor.describe(d)}
				class="text-base text-muted-fg"
			/>
		{:else}
			<h2 class="font-display text-3xl font-bold tracking-tight md:text-4xl">{p.title}</h2>
			{#if p.explanation}<p class="text-muted-fg">{p.explanation}</p>{/if}
		{/if}
	</header>

	{#if p.outputId && p.outputTitle}
		<AdditionTarget
			id={p.outputId}
			title={p.outputTitle}
			posters={p.outputPosters ?? []}
			count={p.outputItemCount ?? 0}
			adding={editor.items}
			pending={p.editable}
			mediaType={p.mediaType}
		/>
	{/if}

	<section
		aria-labelledby="why-heading"
		class="flex max-w-3xl flex-col gap-3 rounded-lg border bg-surface px-5 py-4"
	>
		<h3 id="why-heading" class="font-sans text-sm font-semibold">Why Mithrandir suggested this</h3>
		<ul class="flex flex-col gap-2 text-sm">
			{#each whyLines(p.why, addsTo, p.mediaType) as line (line)}
				<li class="flex gap-2.5">
					<svg viewBox="0 0 24 24" class="mt-0.5 size-4 shrink-0 text-accent" aria-hidden="true">
						<path d="M5 12l5 5L20 7" stroke="currentColor" stroke-width="2.2" fill="none" />
					</svg>
					{line}
				</li>
			{/each}
		</ul>
	</section>

	<section aria-labelledby="films-heading" class="flex flex-col gap-4">
		<h3 id="films-heading" class="text-lg">
			{countOf(p.itemCount, p.mediaType)}{addsTo && p.editable ? ' to add' : ''}
		</h3>
		{#if !p.editable}
			<p class="text-sm text-muted-fg">This proposal can no longer be edited.</p>
		{/if}
		<ItemGrid
			items={editor.items}
			editable={p.editable}
			disabled={busy}
			onremove={(id) => void editor.remove(id)}
			onadd={() => (adding = true)}
			noun={one}
		/>
	</section>

	<ReviewBar {editor} {apply} disabled={busy} {ondelete} />
</article>

<Dialog
	bind:open={adding}
	title={`Add a ${one}`}
	description={`Search the library for a ${one} to add.`}
>
	<ItemSearch
		libraryId={p.libraryId}
		exclude={ids}
		disabled={busy}
		onadd={(item) => void editor.add(item)}
	/>
</Dialog>
