<script lang="ts">
	import { resolve } from '$app/paths';
	import { nouns } from '#lib/library/nouns.ts';
	import { collectionMeta, type CollectionRow } from '#lib/outputs/collections.ts';
	import PosterStack from '../poster/PosterStack.svelte';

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
	class="group flex flex-col gap-2 rounded-md transition motion-safe:hover:-translate-y-0.5 focus-visible:outline-offset-4"
>
	<span aria-hidden="true" class="isolate flex">
		<PosterStack items={output.posters ?? []} total={output.itemCount} max={fan} size="gallery" />
	</span>
	<span class="flex min-w-0 flex-col gap-1 px-1">
		<span class="relative flex items-center gap-2 pointer-coarse:contents">
			<span
				class="line-clamp-2 font-display text-base font-semibold tracking-tight wrap-anywhere group-hover:text-accent sm:text-xl lg:text-2xl"
			>
				{output.title}
			</span>
			{#if output.autoApply}
				<span id={`${id}-auto`} class="sr-only">{auto}.</span>
				<span
					aria-hidden="true"
					class="size-2 shrink-0 rounded-full bg-accent pointer-coarse:contents"
				>
					<span
						class="absolute right-0 bottom-full hidden rounded-sm bg-accent px-2 py-1 text-xs font-medium whitespace-nowrap text-accent-fg group-hover:block group-focus-visible:block pointer-coarse:static pointer-coarse:block pointer-coarse:self-start"
					>
						Auto-add on
					</span>
				</span>
			{/if}
		</span>
		<span {id} class="text-xs wrap-anywhere text-muted-fg sm:text-sm">
			{collectionMeta(output, showLibrary)}
		</span>
	</span>
</a>
