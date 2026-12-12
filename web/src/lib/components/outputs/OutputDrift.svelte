<script lang="ts">
	import { resolve } from '$app/paths';
	import { driftNote, type OutputDetail } from '#lib/outputs/drift.ts';
	import PosterGrid from '../poster/PosterGrid.svelte';
	import RelativeTime from '../poster/RelativeTime.svelte';

	// What Plex gained and lost since Mithrandir wrote a collection, as of
	// the library's last sync. The page shows it only when Plex no longer
	// matches; the hero's line says so in a few words.
	let { output, now = () => new Date() }: { output: OutputDetail; now?: () => Date } = $props();

	const note = $derived(driftNote(output.drift, output.kind));
	const inPlexOnly = $derived(output.drift.inPlexOnly ?? []);
	const notInPlex = $derived(output.drift.notInPlex ?? []);
	const filmHref = (f: { id: string }) => resolve(`libraries/${output.libraryId}/items/${f.id}`);
</script>

<section
	aria-label="Compared with Plex"
	class="flex flex-col gap-2 rounded-lg border border-danger bg-surface p-4"
>
	<p class="text-sm font-medium text-danger">{note.text}</p>
	<p class="text-xs text-muted-fg">
		{#if output.drift.checkedAt}Plex last read <RelativeTime
				at={output.drift.checkedAt}
				{now}
			/>.{/if}
		Re-sync, under More, puts Plex back in line with Mithrandir's films.
	</p>
	{#if inPlexOnly.length}
		<h3 class="mt-2 text-sm font-semibold">In Plex, not added by Mithrandir</h3>
		<PosterGrid items={inPlexOnly} label="In Plex only" href={filmHref} />
	{/if}
	{#if notInPlex.length}
		<h3 class="mt-2 text-sm font-semibold">Added by Mithrandir, no longer in Plex</h3>
		<PosterGrid items={notInPlex} label="Not in Plex" href={filmHref} />
	{/if}
</section>
