<script lang="ts">
	import type { components } from '#lib/api/schema.js';
	import Poster from '../poster/Poster.svelte';

	type Item = components['schemas']['ItemSummary'];

	// A proposal's films or shows as posters. While it can be edited each
	// poster has a remove button and the grid ends with an "Add a film" tile.
	let {
		items,
		editable,
		disabled = false,
		onremove,
		onadd,
		noun = 'movie'
	}: {
		items: Item[];
		editable: boolean;
		/** True while a save is in flight, so edits cannot race each other. */
		disabled?: boolean;
		onremove: (id: string) => void;
		/** Opens the search that adds a film. */
		onadd?: () => void;
		/** What the library holds, for the add tile: film or show. */
		noun?: string;
	} = $props();
</script>

<ul aria-label="Titles" class="grid grid-cols-[repeat(auto-fill,minmax(8.5rem,1fr))] gap-5">
	{#each items as item (item.id)}
		<li aria-label={item.title} class="flex flex-col gap-2">
			<div class="relative">
				<Poster
					itemId={item.id}
					title={item.title}
					sizes="(min-width: 1024px) 12vw, 40vw"
					class="rounded-lg"
				/>
				{#if editable}
					<button
						type="button"
						class="absolute top-2 right-2 flex size-8 items-center justify-center rounded-full bg-bg/80 text-fg hover:bg-bg disabled:opacity-50"
						{disabled}
						aria-label={`Remove ${item.title}`}
						onclick={() => onremove(item.id)}
					>
						<svg viewBox="0 0 24 24" class="size-3.5" aria-hidden="true">
							<path
								d="M6 6l12 12M18 6L6 18"
								stroke="currentColor"
								stroke-width="2.2"
								stroke-linecap="round"
								fill="none"
							/>
						</svg>
					</button>
				{/if}
			</div>
			<span class="truncate text-sm text-muted-fg" title={item.title}>
				<span class="text-fg">{item.title}</span>{item.year ? ` · ${item.year}` : ''}
			</span>
		</li>
	{/each}
	{#if editable && onadd}
		<!-- Not one of the films, so lists of titles do not count it. -->
		<li role="none" class="flex flex-col">
			<button
				type="button"
				class="flex aspect-[2/3] w-full flex-col items-center justify-center gap-2 rounded-lg border border-dashed text-sm text-muted-fg hover:border-fg/40 hover:text-fg disabled:opacity-50"
				{disabled}
				onclick={onadd}
			>
				<svg viewBox="0 0 24 24" class="size-5" aria-hidden="true">
					<path d="M12 5v14M5 12h14" stroke="currentColor" stroke-width="2" fill="none" />
				</svg>
				Add a {noun}
			</button>
		</li>
	{/if}
</ul>
