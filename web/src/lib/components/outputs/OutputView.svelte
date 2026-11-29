<script lang="ts">
	import { goto, invalidateAll } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { driftNote, films, kindLabel, type OutputDetail } from '$lib/outputs/drift';
	import PosterGrid from '../poster/PosterGrid.svelte';
	import OutputAutoApply from './OutputAutoApply.svelte';
	import OutputDelete from './OutputDelete.svelte';
	import OutputFilms from './OutputFilms.svelte';
	import OutputResync from './OutputResync.svelte';
	import RelativeTime from '../poster/RelativeTime.svelte';
	import PageHeader from '../shell/PageHeader.svelte';
	import Badge from '../ui/Badge.svelte';
	import { buttonVariants } from '../ui/button';

	// One managed collection or playlist: its films, and how Plex compares
	// with what Mithrandir added, as of the library's last sync.
	let {
		output,
		now = () => new Date(),
		onsaved = () => invalidateAll(),
		ondeleted = () => goto(resolve(`/libraries/${output.libraryId}/outputs`))
	}: {
		output: OutputDetail;
		now?: () => Date;
		onsaved?: () => Promise<void> | void;
		ondeleted?: () => Promise<void> | void;
	} = $props();

	const note = $derived(driftNote(output.drift, output.kind));
	const items = $derived(output.items ?? []);
	const inPlexOnly = $derived(output.drift.inPlexOnly ?? []);
	const notInPlex = $derived(output.drift.notInPlex ?? []);
	const filmHref = (f: { id: string }) => resolve(`/libraries/${output.libraryId}/items/${f.id}`);
</script>

<PageHeader title={output.title} description={`${kindLabel[output.kind]} · ${films(items.length)}`}>
	{#snippet actions()}
		<!-- eslint-disable svelte/no-navigation-without-resolve -- Plex Web, not an app route -->
		<a
			href={output.plexUrl}
			target="_blank"
			rel="noopener noreferrer"
			class={buttonVariants({ variant: 'secondary' })}
		>
			Open in Plex
		</a>
		<!-- eslint-enable svelte/no-navigation-without-resolve -->
	{/snippet}
</PageHeader>

<div class="flex flex-col gap-8">
	<section
		aria-label="Compared with Plex"
		class="flex flex-col gap-2 rounded-lg border bg-surface p-4"
	>
		<div class="flex flex-wrap items-center gap-2">
			<Badge tone={note.tone}>
				{#if output.drift.status === 'in_sync'}In sync{:else if output.drift.status === 'drifted'}Changed
					in Plex{:else if output.drift.status === 'missing'}Missing from Plex{:else}Not checked{/if}
			</Badge>
			<p class="text-sm">{note.text}</p>
		</div>
		<p class="text-xs text-muted-fg">
			{#if output.lastSyncedAt}Added to Plex <RelativeTime at={output.lastSyncedAt} {now} />.{/if}
			{#if output.drift.checkedAt && output.drift.status !== 'unknown'}
				Plex last read <RelativeTime at={output.drift.checkedAt} {now} />.
			{/if}
		</p>
		{#if inPlexOnly.length}
			<h3 class="mt-2 text-sm font-semibold">In Plex, not added by Mithrandir</h3>
			<PosterGrid items={inPlexOnly} label="In Plex only" href={filmHref} />
		{/if}
		{#if notInPlex.length}
			<h3 class="mt-2 text-sm font-semibold">Added by Mithrandir, no longer in Plex</h3>
			<PosterGrid items={notInPlex} label="Not in Plex" href={filmHref} />
		{/if}
		<OutputResync {output} onsynced={onsaved} />
	</section>

	{#if output.kind === 'collection'}
		<OutputAutoApply {output} {onsaved} {now} />
	{/if}

	<OutputFilms {output} {onsaved} />

	<OutputDelete {output} {ondeleted} />
</div>
