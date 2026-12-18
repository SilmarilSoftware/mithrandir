<script lang="ts">
	import { resolve } from '$app/paths';
	import { nouns } from '#lib/library/nouns.ts';
	import { collectionMeta, type CollectionRow } from '#lib/outputs/collections.ts';
	import PosterStack from '../poster/PosterStack.svelte';
	import Badge from '../ui/Badge.svelte';

	// One managed collection or playlist on the Collections tab: a cover with
	// its first posters fanned out, its title and "Collection · 13 films",
	// naming the library when the page shows every library. The whole card
	// opens it.
	let { output, showLibrary = false }: { output: CollectionRow; showLibrary?: boolean } = $props();

	const id = $derived(`collection-${output.id}`);
	const auto = $derived(`New ${nouns(output.mediaType).many} that fit are added automatically`);
	// Up to three posters, and no empty slots, so the fan sits in the middle.
	const fan = $derived(Math.min(3, Math.max(1, output.posters?.length ?? 0)));
</script>

<a
	href={resolve(`collections/${output.id}`)}
	aria-label={output.title}
	aria-describedby={output.autoApply ? `${id} ${id}-auto` : id}
	class="group flex flex-col overflow-hidden rounded-lg border bg-surface transition motion-safe:hover:-translate-y-0.5 hover:border-muted-fg/60 hover:shadow-lg focus-visible:outline-2 focus-visible:outline-ring"
>
	<span
		class="relative flex h-28 items-center justify-center bg-linear-to-b from-raised to-surface sm:h-44"
	>
		<span aria-hidden="true" class="flex">
			<PosterStack items={output.posters ?? []} total={output.itemCount} max={fan} size="lg" />
		</span>
		{#if output.autoApply}
			<span id={`${id}-auto`} class="sr-only">{auto}.</span>
			<span aria-hidden="true" title={auto} class="absolute top-2 left-2 z-10 sm:top-3 sm:left-3">
				<Badge tone="accent">Auto-add on</Badge>
			</span>
		{/if}
	</span>
	<span class="flex min-w-0 flex-col gap-1 px-3 pt-1 pb-3 sm:px-4 sm:pb-4">
		<span
			class="line-clamp-2 font-display text-base font-semibold tracking-tight wrap-anywhere sm:text-lg"
		>
			{output.title}
		</span>
		<span {id} class="text-xs text-muted-fg sm:text-sm">{collectionMeta(output, showLibrary)}</span>
	</span>
</a>
