<script lang="ts">
	import { resolve } from '$app/paths';
	import { countOf } from '#lib/library/nouns.ts';
	import PosterStack from '../poster/PosterStack.svelte';

	// The collection an addition adds to, as it is now, beside the films the
	// addition brings: so it reads as "this collection, plus these", never
	// as a new collection. pending is true while the addition can still be
	// added, when the count after adding it is worth saying.
	type Film = { id: string; title: string };
	let {
		id,
		title,
		posters,
		count,
		adding,
		pending,
		mediaType = 'movie'
	}: {
		id: string;
		title: string;
		posters: Film[];
		count: number;
		adding: Film[];
		pending: boolean;
		/** The library's media type, so a TV library counts shows. */
		mediaType?: string;
	} = $props();

	const films = (n: number) => countOf(n, mediaType);
</script>

<section
	aria-label="Existing collection"
	class="flex max-w-3xl flex-wrap items-center gap-x-6 gap-y-3 rounded-lg border bg-surface px-5 py-4"
>
	<div class="flex items-center gap-2">
		<PosterStack items={posters} total={count} max={3} size="md" />
		<span
			aria-hidden="true"
			class="grid size-7 shrink-0 place-items-center rounded-full bg-accent text-accent-fg"
		>
			<svg viewBox="0 0 24 24" class="size-4">
				<path d="M12 5v14M5 12h14" stroke="currentColor" stroke-width="3" stroke-linecap="round" />
			</svg>
		</span>
		<PosterStack items={adding} max={3} size="md" />
	</div>
	<div class="flex min-w-48 flex-1 flex-col gap-1">
		<p class="text-xs tracking-wider text-muted-fg uppercase">Existing collection</p>
		<a
			class="truncate font-display text-xl font-semibold underline-offset-4 hover:underline"
			href={resolve(`collections/${id}`)}
		>
			{title}
		</a>
		<p class="text-sm text-muted-fg">
			{#if pending}
				{films(count)} now, {films(count + adding.length)} once you add {adding.length === 1
					? 'this one'
					: 'these'}
			{:else}
				{films(count)}
			{/if}
		</p>
	</div>
</section>
