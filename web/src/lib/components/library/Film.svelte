<script lang="ts">
	import type { components } from '$lib/api/schema';
	import Poster from '../poster/Poster.svelte';
	import ItemFacts from './ItemFacts.svelte';

	// A film page: a large poster beside its title, year, people, genres, and
	// the proposals and Plex collections it is in. On a phone the poster sits
	// above.
	let { item }: { item: components['schemas']['ItemDetail'] } = $props();
</script>

<article aria-labelledby="film-title" class="flex flex-col gap-8 sm:flex-row sm:items-start">
	<div class="w-48 shrink-0 sm:w-64">
		<Poster
			itemId={item.id}
			title={item.title}
			sizes="(min-width: 640px) 16rem, 12rem"
			class="rounded-lg shadow-lg"
		/>
	</div>
	<div class="flex min-w-0 flex-1 flex-col gap-6">
		<header class="flex flex-col gap-1">
			<h2 id="film-title" class="text-3xl font-bold tracking-tight">{item.title}</h2>
			{#if item.year}<p class="text-muted-fg">{item.year}</p>{/if}
		</header>
		<ItemFacts {item} />
	</div>
</article>
