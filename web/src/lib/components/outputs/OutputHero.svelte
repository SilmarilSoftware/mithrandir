<script lang="ts">
	import { openInPlex } from '#lib/demo.svelte.ts';
	import { chatsIn, countOf, nouns } from '#lib/library/nouns.ts';
	import { driftNote, kindLabel, type OutputDetail } from '#lib/outputs/drift.ts';
	import PosterStack from '../poster/PosterStack.svelte';
	import RelativeTime from '../poster/RelativeTime.svelte';
	import { buttonVariants } from '../ui/button';
	import OutputAutoApply from './OutputAutoApply.svelte';
	import OutputChat from './OutputChat.svelte';
	import OutputDelete from './OutputDelete.svelte';
	import OutputMore from './OutputMore.svelte';
	import OutputSync from './OutputSync.svelte';

	// The top of a collection or playlist page: a fan of its first posters
	// beside "Collection · Movies", the title, "13 films · added to Plex 2
	// days ago · in step with Plex", then Open in Plex, Chat about it and a
	// More menu holding Sync from Plex, Sync to Plex and Delete. A collection's auto-apply switch
	// is a row underneath. On a phone the posters sit above the text.
	let {
		output,
		now = () => new Date(),
		onsaved,
		ondeleted
	}: {
		output: OutputDetail;
		now?: () => Date;
		onsaved: () => Promise<void> | void;
		ondeleted: () => Promise<void> | void;
	} = $props();

	const note = $derived(driftNote(output.drift, output.kind, output.mediaType));
	const many = $derived(nouns(output.mediaType).many);
	const tone = { success: 'text-success', danger: 'text-danger', neutral: 'text-muted-fg' };
	const noun = $derived(output.kind === 'collection' ? 'collection' : 'playlist');
	const count = $derived((output.items ?? []).length);
	const titleId = $props.id();
	// Up to four posters, and no empty slots, so the fan sits in the middle.
	const fan = $derived(Math.min(4, Math.max(1, output.posters?.length ?? 0)));

	let fromPlex: OutputSync;
	let toPlex: OutputSync;
	let deleter: OutputDelete;
	let pulling = $state(false);
	let pushing = $state(false);
	let deleting = $state(false);

	/** Sync from or to Plex, as the More menu does. */
	export function sync(direction: 'from' | 'to') {
		(direction === 'from' ? fromPlex : toPlex).start();
	}
</script>

<section
	aria-labelledby={titleId}
	class="flex flex-col gap-6 rounded-lg border bg-surface p-5 sm:flex-row sm:items-center sm:gap-10 sm:p-8"
>
	<div class="flex shrink-0 justify-center">
		<PosterStack items={output.posters ?? []} total={output.itemCount} max={fan} size="xl" />
	</div>
	<div class="flex min-w-0 flex-1 flex-col gap-3">
		<p class="text-xs font-semibold tracking-wider text-muted-fg uppercase">
			{kindLabel[output.kind]} · {output.libraryTitle}
		</p>
		<h2 id={titleId} class="text-3xl font-bold tracking-tight sm:text-4xl">{output.title}</h2>
		<p class="text-muted-fg">
			{countOf(count, output.mediaType)}
			{#if output.lastSyncedAt}· added to Plex <RelativeTime at={output.lastSyncedAt} {now} />{/if}
			· <span class={['font-medium', tone[note.tone]]} title={note.text}>{note.short}</span>
		</p>
		<div class="mt-1 flex flex-wrap items-center gap-2">
			<!-- eslint-disable svelte/no-navigation-without-resolve -- Plex Web, not an app route -->
			<a
				href={output.plexUrl}
				target="_blank"
				onclick={openInPlex}
				rel="noopener noreferrer"
				class={buttonVariants({ variant: 'primary' })}
			>
				Open in Plex
			</a>
			<!-- eslint-enable svelte/no-navigation-without-resolve -->
			{#if chatsIn(output.mediaType)}<OutputChat {output} />{/if}
			<OutputMore
				actions={[
					{
						label: 'Sync from Plex',
						hint: `Keep the ${many} the ${noun} has in Plex now`,
						disabled: pulling || pushing,
						onselect: () => sync('from')
					},
					{
						label: 'Sync to Plex…',
						hint: `Make Plex match Mithrandir's ${many}`,
						disabled: pulling || pushing,
						onselect: () => sync('to')
					},
					{
						label: `Delete ${noun}`,
						danger: true,
						disabled: deleting,
						onselect: () => deleter.ask()
					}
				]}
			/>
		</div>
		<OutputSync
			bind:this={fromPlex}
			bind:busy={pulling}
			direction="from"
			{output}
			onsynced={onsaved}
		/>
		<OutputSync bind:this={toPlex} bind:busy={pushing} direction="to" {output} onsynced={onsaved} />
		<OutputDelete bind:this={deleter} bind:busy={deleting} menu {output} {ondeleted} />
		{#if output.kind === 'collection'}
			<OutputAutoApply {output} {onsaved} {now} />
		{/if}
	</div>
</section>
